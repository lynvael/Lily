import { create } from "zustand";
import type {
  Backend,
  ContextOccupancy,
  Message,
  ReplyEventDTO,
  VoiceTranscriptEvent,
} from "../../shared/api/backend";
import { errorMessage } from "../../shared/lib/utils.ts";
import { uiFailureFrom, type UiFailure } from "../../shared/lib/uiFailure.ts";
import {
  applyReplyEventToMessages,
  contextAfterTerminal,
  emptyMessageFields,
} from "./replyEvent.ts";
import { recordReplyFailure, type ReplyFailures } from "./replyFailures.ts";
import {
  createBannerTracking,
  isBannerOwnedBy,
  trackBanner,
  type BannerOwner,
} from "./bannerError.ts";
import {
  mergeReconcileMessages,
  mergeSnapshotMessages,
  streamingAssistantId,
} from "./chatHistory.ts";
import {
  appendNewerWindow,
  appendOlderWindow,
  createNewestWindow,
  updateWindowItems,
  type PageWindow,
} from "../../shared/lib/pageWindow.ts";
import {
  mergeRecoveredText,
  planVoiceDraftRecovery,
  restoreDraftText,
  type RecoveredVoiceDraft,
} from "./chatDraft.ts";

const HISTORY_PAGE_LIMIT = 50;

const keyOfMessage = (message: Message): string => message.id;

export type ChatBackend = Pick<Backend, "getHistory" | "sendMessage" | "cancelReply">;

export interface ChatState {
  /** Loaded dialogue window in ascending order (system messages are hidden). */
  messages: Message[];
  /** Context occupancy of the last assistant reply with stats; null when unknown. */
  context: ContextOccupancy | null;
  /** True once the newest history page has been loaded. */
  messagesLoaded: boolean;
  /** True while the initial history load or retry is in flight. */
  loadingMessages: boolean;
  historyFetching: boolean;
  historyError: string | null;
  olderCursor: string;
  newerCursor: string;
  loadingOlder: boolean;
  loadingNewer: boolean;
  olderError: string | null;
  newerError: string | null;
  sending: boolean;
  cancelling: boolean;
  /** ID of the assistant message currently streaming (null — no active reply). */
  streamingMessageId: string | null;
  /** Single composer draft; session-only. */
  draft: string;
  /** Generic dictation error label retained after a recovered draft is consumed. */
  voiceRecoveryNotice: string | null;
  /** Chat banner failure (errors not tied to a message). */
  error: UiFailure | null;
  /** Session-only reply diagnostics keyed by assistant message id. */
  replyFailures: ReplyFailures;

  loadHistory: () => Promise<void>;
  retryLoadHistory: () => Promise<void>;
  loadOlderHistory: () => Promise<void>;
  loadNewerHistory: () => Promise<void>;
  /** Resolves false when refused or when the send RPC failed. */
  sendMessage: (text: string) => Promise<boolean>;
  cancelReply: () => Promise<void>;
  applyReplyEvent: (event: ReplyEventDTO) => void;
  applyVoiceTranscript: (event: VoiceTranscriptEvent) => void;
  reconcileHistory: () => Promise<void>;
  dismissError: () => void;
  setDraft: (text: string) => void;
  /** Restores text only when the draft is empty; returns whether it wrote. */
  restoreDraft: (text: string) => boolean;
  /** Appends recovered voice text to the typed draft without overwriting it. */
  mergeDraft: (text: string) => boolean;
  /** Applies a drained recoverable voice draft once per version; returns whether it applied. */
  applyRecoveredVoiceDraft: (draft: RecoveredVoiceDraft) => boolean;
  dismissVoiceRecoveryNotice: () => void;
}

export function createChatStore(backend: () => ChatBackend) {
  return create<ChatState>()((set, get) => {
    let historyWindow: PageWindow<Message> = createNewestWindow(
      { items: [], olderCursor: "", newerCursor: "" },
      keyOfMessage,
    );
    let historySeq = 0;
    let olderSeq = 0;
    let newerSeq = 0;
    let inFlightReconcile = false;
    let pendingReconcile = false;
    let liveMessagesVersion = 0;
    let optimisticSeq = 0;
    const liveMessageVersions = new Map<string, number>();
    // Assistant streams that overlapped a history load; their merged live copy
    // can lack earlier reasoning/tool artifacts, so the terminal reconciles.
    const overlappedStreamMessageIds = new Set<string>();
    // Reply IDs that already received their single terminal event.
    const settledReplyMessageIds = new Set<string>();
    // Optimistic user placeholders replaced by the canonical snapshot on reconcile.
    const optimisticUserIds = new Set<string>();
    // Identity of the current error banner: a successful reload clears only the
    // banner it recovered from, never a newer unrelated error.
    let bannerTracking = createBannerTracking();
    let handledVoiceRecoveryVersion = 0;

    const errorBanner = (
      failure: UiFailure | null,
      owner?: BannerOwner,
    ): { error: UiFailure | null } => {
      bannerTracking = trackBanner(bannerTracking, failure !== null, owner);
      return { error: failure };
    };

  const clearOwnedBanner = (owner: BannerOwner): { error?: UiFailure | null } => {
    if (isBannerOwnedBy(bannerTracking, owner)) {
      return errorBanner(null);
    }
    return {};
  };

  const markLiveMessage = (id: string): void => {
    liveMessagesVersion += 1;
    liveMessageVersions.set(id, liveMessagesVersion);
  };

  const liveTouchedAfter = (id: string, startVersion: number): boolean =>
    (liveMessageVersions.get(id) ?? -1) > startVersion;

  const touchedAfter = (startVersion: number) => (id: string): boolean =>
    liveTouchedAfter(id, startVersion);

  const markOverlappedStreams = (messages: readonly Message[]): void => {
    for (const message of messages) {
      if (
        message.role === "assistant" &&
        (message.status === "streaming" || message.status === "pending")
      ) {
        overlappedStreamMessageIds.add(message.id);
      }
    }
  };

  const commitMessages = (
    updater: (messages: Message[]) => Message[],
    patch: Partial<ChatState> = {},
  ): void => {
    set((state) => {
      const messages = updater(state.messages);
      historyWindow = updateWindowItems(historyWindow, messages);
      return { messages, ...patch };
  });
  };

  const reconcileNow = async (allowedReplyId: string | null = null): Promise<void> => {
    inFlightReconcile = true;
    const seq = ++historySeq;
    olderSeq += 1;
    newerSeq += 1;
    const startVersion = liveMessagesVersion;
    const dropped = new Set(optimisticUserIds);
    set({
      loadingOlder: false,
      loadingNewer: false,
      olderError: null,
      newerError: null,
    });
    try {
      const page = await backend().getHistory("", "older", HISTORY_PAGE_LIMIT);
      if (seq !== historySeq) {
        return;
      }
      const current = get();
      const activeReplyId = current.streamingMessageId;
      const allowed =
        allowedReplyId !== null &&
        (activeReplyId === allowedReplyId ||
          (!current.sending &&
            activeReplyId === null &&
            settledReplyMessageIds.has(allowedReplyId)));
      if (!allowed && (current.sending || activeReplyId !== null)) {
        pendingReconcile = true;
        return;
      }
      for (const id of dropped) {
        optimisticUserIds.delete(id);
      }
      const snapshot = page.messages.filter((message) => message.role !== "system");
      const items = mergeReconcileMessages(
        snapshot,
        current.messages,
        touchedAfter(startVersion),
        dropped,
      );
      const base = updateWindowItems(historyWindow, current.messages);
      const nextWindow =
        base.pages.length <= 1
          ? createNewestWindow(
              {
                items,
                olderCursor: page.olderCursor,
                newerCursor: page.newerCursor,
              },
              keyOfMessage,
            )
          : { ...base, items, newerCursor: page.newerCursor };
      historyWindow = nextWindow;
      overlappedStreamMessageIds.clear();
      markOverlappedStreams(items);
      const clear = clearOwnedBanner("history");
      set({
        messages: items,
        olderCursor: nextWindow.olderCursor,
        newerCursor: nextWindow.newerCursor,
        context: page.context ?? current.context ?? null,
        loadingMessages: false,
        historyFetching: false,
        historyError: null,
        messagesLoaded: true,
        streamingMessageId: streamingAssistantId(items),
        ...clear,
      });
    } catch (error) {
      if (seq !== historySeq) {
        return;
      }
      const current = get();
      if (current.messagesLoaded) {
        set({
          loadingMessages: false,
          historyFetching: false,
          ...errorBanner(uiFailureFrom("history.load", error), "history"),
        });
      } else {
        set({
          loadingMessages: false,
          historyFetching: false,
          historyError: errorMessage(error),
        });
      }
    } finally {
      inFlightReconcile = false;
      void pumpPending();
    }
  };

  const pumpPending = (): Promise<void> | null => {
    if (!pendingReconcile) {
      return null;
    }
    const state = get();
    if (state.loadingMessages) {
      return null;
    }
    if (!state.messagesLoaded) {
      pendingReconcile = false;
      return get().loadHistory();
    }
    if (inFlightReconcile) {
      return null;
    }
    if (state.sending || state.streamingMessageId !== null) {
      return null;
    }
    pendingReconcile = false;
    return reconcileNow();
  };

  const requestReconcile = (): Promise<void> | null => {
    pendingReconcile = true;
    return pumpPending();
  };

  return {
    messages: [],
    context: null,
    messagesLoaded: false,
    loadingMessages: false,
    historyFetching: false,
    historyError: null,
    olderCursor: "",
    newerCursor: "",
    loadingOlder: false,
    loadingNewer: false,
    olderError: null,
    newerError: null,
    sending: false,
    cancelling: false,
    streamingMessageId: null,
    draft: "",
    voiceRecoveryNotice: null,
    error: null,
    replyFailures: {},

    loadHistory: async () => {
      const seq = ++historySeq;
      olderSeq += 1;
      newerSeq += 1;
      pendingReconcile = false;
      const startVersion = liveMessagesVersion;
      set({
        loadingMessages: true,
        historyFetching: true,
        historyError: null,
        loadingOlder: false,
        loadingNewer: false,
        olderError: null,
        newerError: null,
      });
      try {
        const page = await backend().getHistory("", "older", HISTORY_PAGE_LIMIT);
        if (seq !== historySeq) {
          return;
        }
        const current = get();
        const snapshot = page.messages.filter((message) => message.role !== "system");
        const items =
          liveMessagesVersion !== startVersion
            ? mergeSnapshotMessages(snapshot, current.messages, touchedAfter(startVersion))
            : snapshot;
        const nextWindow = createNewestWindow(
          {
            items,
            olderCursor: page.olderCursor,
            newerCursor: page.newerCursor,
          },
          keyOfMessage,
        );
        historyWindow = nextWindow;
        overlappedStreamMessageIds.clear();
        markOverlappedStreams(nextWindow.items);
        const clear = clearOwnedBanner("history");
        set({
          messages: nextWindow.items,
          olderCursor: nextWindow.olderCursor,
          newerCursor: nextWindow.newerCursor,
          context: page.context ?? current.context ?? null,
          loadingMessages: false,
          historyFetching: false,
          historyError: null,
          messagesLoaded: true,
          streamingMessageId:
            current.streamingMessageId ?? streamingAssistantId(nextWindow.items),
          ...clear,
        });
        void pumpPending();
      } catch (error) {
        if (seq !== historySeq) {
          return;
        }
        const current = get();
        if (current.messagesLoaded) {
          set({
            loadingMessages: false,
            historyFetching: false,
            ...errorBanner(uiFailureFrom("history.load", error), "history"),
          });
        } else {
          set({
            loadingMessages: false,
            historyFetching: false,
            historyError: errorMessage(error),
          });
        }
      }
    },

    retryLoadHistory: async () => {
      if (get().loadingMessages) {
        return;
      }
      await get().loadHistory();
    },

    loadOlderHistory: async () => {
      const state = get();
      if (!state.messagesLoaded || state.olderCursor === "" || state.loadingOlder) {
        return;
      }
      const historyAtStart = historySeq;
      const seq = ++olderSeq;
      const cursor = state.olderCursor;
      set({ loadingOlder: true, olderError: null });
      try {
        const page = await backend().getHistory(cursor, "older", HISTORY_PAGE_LIMIT);
        if (seq !== olderSeq || historyAtStart !== historySeq) {
          return;
        }
        const current = get();
        const base = updateWindowItems(historyWindow, current.messages);
        const nextWindow = appendOlderWindow(
          base,
          {
            items: page.messages.filter((message) => message.role !== "system"),
            olderCursor: page.olderCursor,
            newerCursor: page.newerCursor,
          },
          keyOfMessage,
        );
        historyWindow = nextWindow;
        set({
          messages: nextWindow.items,
          olderCursor: nextWindow.olderCursor,
          newerCursor: nextWindow.newerCursor,
          loadingOlder: false,
          olderError: null,
        });
      } catch (error) {
        if (seq !== olderSeq || historyAtStart !== historySeq) {
          return;
        }
        set({ loadingOlder: false, olderError: errorMessage(error) });
      }
    },

    loadNewerHistory: async () => {
      const state = get();
      if (!state.messagesLoaded || state.newerCursor === "" || state.loadingNewer) {
        return;
      }
      const historyAtStart = historySeq;
      const seq = ++newerSeq;
      const cursor = state.newerCursor;
      set({ loadingNewer: true, newerError: null });
      try {
        const page = await backend().getHistory(cursor, "newer", HISTORY_PAGE_LIMIT);
        if (seq !== newerSeq || historyAtStart !== historySeq) {
          return;
        }
        const current = get();
        const base = updateWindowItems(historyWindow, current.messages);
        const nextWindow = appendNewerWindow(
          base,
          {
            items: page.messages.filter((message) => message.role !== "system"),
            olderCursor: page.olderCursor,
            newerCursor: page.newerCursor,
          },
          keyOfMessage,
        );
        historyWindow = nextWindow;
        set({
          messages: nextWindow.items,
          olderCursor: nextWindow.olderCursor,
          newerCursor: nextWindow.newerCursor,
          loadingNewer: false,
          newerError: null,
        });
      } catch (error) {
        if (seq !== newerSeq || historyAtStart !== historySeq) {
          return;
        }
        set({ loadingNewer: false, newerError: errorMessage(error) });
      }
    },

    sendMessage: async (text) => {
      const trimmed = text.trim();
      const state = get();
      if (
        !trimmed ||
        state.sending ||
        state.streamingMessageId !== null ||
        !state.messagesLoaded
      ) {
        return false;
      }

      const tempId = `temp_${Date.now()}_${++optimisticSeq}`;
      const timestamp = new Date().toISOString();
      const optimistic: Message = {
        id: tempId,
        role: "user",
        content: trimmed,
        ...emptyMessageFields(),
        status: "completed",
        createdAt: timestamp,
        updatedAt: timestamp,
        stats: null,
      };
      optimisticUserIds.add(tempId);
      markLiveMessage(tempId);
      const clear = errorBanner(null);
      commitMessages((messages) => [...messages, optimistic], {
        sending: true,
        ...clear,
      });

      try {
        const replyID = await backend().sendMessage(trimmed);
        const settled = settledReplyMessageIds.has(replyID);
        set((current) => ({
          sending: false,
          ...(!settled && current.streamingMessageId === null
            ? { streamingMessageId: replyID }
            : {}),
        }));
        void pumpPending();
        return true;
      } catch (error) {
        optimisticUserIds.delete(tempId);
        liveMessagesVersion += 1;
        liveMessageVersions.delete(tempId);
        const current = get();
        const nextMessages = current.messages.filter((message) => message.id !== tempId);
        historyWindow = updateWindowItems(historyWindow, nextMessages);
        const banner = errorBanner(uiFailureFrom("message.send", error));
        set({
          messages: nextMessages,
          sending: false,
          draft: restoreDraftText(current.draft, trimmed),
          ...banner,
        });
        void pumpPending();
        return false;
      }
    },

    cancelReply: async () => {
      const { cancelling, streamingMessageId } = get();
      if (cancelling || !streamingMessageId) {
        return;
      }
      set({ cancelling: true });
      try {
        // The terminal UI state waits for reply.cancelled instead of assuming it.
        await backend().cancelReply(streamingMessageId);
      } catch (error) {
        set({ ...errorBanner(uiFailureFrom("reply.cancel", error)) });
      } finally {
        set({ cancelling: false });
        void pumpPending();
      }
    },

    applyReplyEvent: (event) => {
      if (
        event.kind === "activity" &&
        (!event.messageId ||
          ((event.entries ?? []).length === 0 && (event.rounds ?? []).length === 0))
      ) {
        return;
      }
      const terminal =
        event.kind === "done" || event.kind === "failed" || event.kind === "cancelled";
      if (terminal && event.messageId) {
        settledReplyMessageIds.add(event.messageId);
      }
      const lateActivity =
        event.kind === "activity" &&
        event.messageId !== "" &&
        settledReplyMessageIds.has(event.messageId);

      if (event.kind === "failed" && event.messageId) {
        const messageId = event.messageId;
        set((state) => {
          const replyFailures = recordReplyFailure(state.replyFailures, messageId, event.error);
          return replyFailures === state.replyFailures ? state : { replyFailures };
        });
      }

      // If the stream fails before the first event, messageId may be empty —
      // then show the error without touching the thread.
      if (!event.messageId) {
        set({
          streamingMessageId: null,
          ...(event.kind === "failed"
            ? errorBanner(uiFailureFrom("reply.generate", event.error))
            : {}),
        });
        if (terminal) {
          pendingReconcile = true;
          void pumpPending();
        }
        return;
      }

      const messageId = event.messageId;
      const timestamp = new Date().toISOString();

      switch (event.kind) {
        case "started":
        case "delta":
        case "reasoning":
        case "tool": {
          markLiveMessage(messageId);
          commitMessages(
            (messages) => applyReplyEventToMessages(messages, event, timestamp),
            settledReplyMessageIds.has(messageId) ? {} : { streamingMessageId: messageId },
          );
          if (event.kind === "started") {
            if (inFlightReconcile) {
              pendingReconcile = true;
            } else {
              void reconcileNow(event.messageId);
            }
          }
          break;
        }

        case "activity": {
          if (!lateActivity) {
            markLiveMessage(messageId);
          }
          set((state) => {
            const messages = applyReplyEventToMessages(state.messages, event, timestamp);
            historyWindow = updateWindowItems(historyWindow, messages);
            const target = messages.find((message) => message.id === messageId);
            const live = target?.status === "streaming" || target?.status === "pending";
            return {
              messages,
              streamingMessageId: live ? messageId : state.streamingMessageId,
            };
          });
          break;
        }

        case "done":
        case "failed":
        case "cancelled": {
          markLiveMessage(messageId);
          commitMessages((messages) => applyReplyEventToMessages(messages, event, timestamp), {
            context: contextAfterTerminal(get().context, event.stats),
            streamingMessageId: null,
          });
          if (overlappedStreamMessageIds.delete(messageId)) {
            pendingReconcile = true;
          }
          pendingReconcile = true;
          void pumpPending();
          break;
        }
      }
    },

    applyVoiceTranscript: (_event) => {
      // Transcripts have no message id; canonical user messages arrive through
      // history reconciliation from reply.started and the terminal event.
    },

    reconcileHistory: async () => {
      await requestReconcile();
    },

    dismissError: () => set({ ...errorBanner(null) }),

    setDraft: (text) => {
      set({ draft: text });
    },

    restoreDraft: (text) => {
      const current = get().draft;
      const next = restoreDraftText(current, text);
      if (next === current) {
        return false;
      }
      set({ draft: next });
      return true;
    },

    mergeDraft: (text) => {
      const current = get().draft;
      const next = mergeRecoveredText(current, text);
      if (next === current) {
        return false;
      }
      set({ draft: next });
      return true;
    },

    applyRecoveredVoiceDraft: (voiceDraft) => {
      const current = get();
      const plan = planVoiceDraftRecovery(
        handledVoiceRecoveryVersion,
        current.voiceRecoveryNotice,
        voiceDraft,
      );
      if (plan === null) {
        return false;
      }
      handledVoiceRecoveryVersion = voiceDraft.version;
      const draft = mergeRecoveredText(current.draft, plan.mergeText);
      if (draft !== current.draft || plan.notice !== current.voiceRecoveryNotice) {
        set({ draft, voiceRecoveryNotice: plan.notice });
      }
      return true;
    },

    dismissVoiceRecoveryNotice: () => {
      if (get().voiceRecoveryNotice !== null) {
        set({ voiceRecoveryNotice: null });
      }
    },
  };
  });
}
