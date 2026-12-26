import { create } from "zustand";
import {
  getBackend,
  type ContextOccupancy,
  type ConversationCreatedEvent,
  type ConversationSummary,
  type Message,
  type MessageStats,
  type MessageToolCall,
  type ReplyEventDTO,
  type VoiceTranscriptEvent,
} from "../lib/backend";
import { errorMessage } from "../lib/utils";
import { useVoiceStore } from "./voiceStore";

const VOICE_TEMP_PREFIX = "temp_voice_";

function emptyMessageFields(): Pick<Message, "reasoning" | "toolCalls"> {
  return { reasoning: "", toolCalls: [] };
}

// Mirrors the backend rule: a failed or cancelled reply settles tool calls
// left running (no per-call event is emitted on terminal transitions).
function settleRunningToolCalls(
  toolCalls: MessageToolCall[],
  status: "failed" | "cancelled",
): MessageToolCall[] {
  if (!toolCalls.some((call) => call.status === "running")) {
    return toolCalls;
  }
  return toolCalls.map((call) =>
    call.status === "running"
      ? { ...call, status, ...(status === "failed" ? { isError: true } : {}) }
      : call,
  );
}

function contextAfterTerminal(
  current: ContextOccupancy | null,
  stats: MessageStats | null | undefined,
): ContextOccupancy | null {
  if (!stats) {
    return current;
  }
  if (stats.contextTokens == null) {
    return null;
  }
  return { usedTokens: stats.contextTokens, windowTokens: stats.contextWindow };
}

/** A send whose RPC failed after the user left (or while deleting) its conversation. */
export interface FailedSend {
  conversationId: string;
  text: string;
  error: string;
}

interface ChatState {
  conversations: ConversationSummary[];
  /** Conversations whose deletion is in flight; selection is blocked meanwhile. */
  deletingConversationIds: string[];
  /** Conversations whose deletion succeeded (tombstoned); actions and late events are refused. */
  deletedConversationIds: string[];
  activeConversationId: string | null;
  /** Conversation waiting on a guarded voice target before it can be shown. */
  pendingConversationId: string | null;
  /** Messages of the active conversation (system messages are not shown). */
  messages: Message[];
  /** Context occupancy of the last assistant reply with stats; null when unknown. */
  context: ContextOccupancy | null;
  loadingList: boolean;
  loadingMessages: boolean;
  /** True while a history load or reconcile fetch is in flight for the active conversation. */
  historyFetching: boolean;
  /** True once the active conversation's stored messages were loaded. */
  messagesLoaded: boolean;
  /** Failure of the last history load for the active conversation. */
  historyError: string | null;
  sending: boolean;
  cancelling: boolean;
  /** ID of the assistant message currently streaming (null — no stream). */
  streamingMessageId: string | null;
  /** Conversation of the active voice turn (for transcript/reply reconcile). */
  voiceTurnConversationId: string | null;
  error: string | null;
  /** Failed sends retained per conversation until restored, dismissed or resubmitted. */
  failedSends: Record<string, FailedSend>;

  loadConversations: () => Promise<void>;
  selectConversation: (
    id: string,
    options?: { skipVoiceSync?: boolean },
  ) => Promise<void>;
  retryLoadMessages: () => Promise<void>;
  createConversation: () => Promise<void>;
  deleteConversation: (id: string) => Promise<void>;
  /** Resolves false when the send is refused (locked conversation, busy, not loaded). */
  sendMessage: (text: string) => Promise<boolean>;
  cancelGeneration: () => Promise<void>;
  applyReplyEvent: (event: ReplyEventDTO) => void;
  applyVoiceTranscript: (event: VoiceTranscriptEvent) => void;
  reconcileConversation: (conversationId: string) => Promise<void>;
  handleConversationCreated: (event: ConversationCreatedEvent) => Promise<void>;
  dismissError: () => void;
  clearFailedSend: (conversationId: string) => void;
}

export const useChatStore = create<ChatState>()((set, get) => {
  let listRequestSeq = 0;
  let selectionRequestSeq = 0;
  let selectionTargetId: string | null = null;
  let voiceTempSeq = 0;
  let liveMessagesVersion = 0;
  const liveMessageVersions = new Map<string, number>();
  // Assistant streams that overlapped a history load/switch; their merged live
  // copy can lack earlier reasoning/tool artifacts, so the terminal reconciles.
  const overlappedStreamMessageIds = new Set<string>();
  // Scheduler: one authoritative snapshot fetch at a time (initial load or
  // reconcile) plus one pending refresh marker. Switching invalidates the
  // in-flight fetch and may start a new RPC while the invalidated one settles.
  let fetchSeq = 0;
  let inFlight: { conversationId: string; seq: number } | null = null;
  let pendingReconcileId: string | null = null;
  const deletingIds = new Set<string>();
  // Deleted conversations stay tombstoned so a stale list response cannot resurrect them.
  const deletedIds = new Set<string>();
  // Dedupe repeated voice.transcript events for the same utterance.
  let lastVoiceTranscriptKey: string | null = null;
  // Identity of the current error banner: reconcile success clears only the
  // history-failure banner it recovered from, never a newer unrelated error.
  let errorBannerSeq = 0;
  let historyBannerSeq: number | null = null;
  const errorBanner = (
    message: string | null,
    history = false,
  ): { error: string | null } => {
    errorBannerSeq += 1;
    historyBannerSeq = history && message !== null ? errorBannerSeq : null;
    return { error: message };
  };

  const isInactive = (conversationId: string): boolean =>
    get().activeConversationId !== conversationId || deletedIds.has(conversationId);

  const markLiveMessage = (id: string): void => {
    liveMessagesVersion += 1;
    liveMessageVersions.set(id, liveMessagesVersion);
  };

  const liveTouchedAfter = (id: string, startVersion: number): boolean =>
    (liveMessageVersions.get(id) ?? -1) > startVersion;

  const markOverlappedStreams = (messages: Message[]): void => {
    for (const message of messages) {
      if (
        message.role === "assistant" &&
        (message.status === "streaming" || message.status === "pending")
      ) {
        overlappedStreamMessageIds.add(message.id);
      }
    }
  };

  const mergeSnapshotMessages = (
    snapshotMessages: Message[],
    currentMessages: Message[],
    startVersion: number,
  ): Message[] => {
    const snapshotIds = new Set(snapshotMessages.map((message) => message.id));
    const currentById = new Map(currentMessages.map((message) => [message.id, message]));
    const merged = snapshotMessages.map((message) => {
      if (!liveTouchedAfter(message.id, startVersion)) {
        return message;
      }
      return currentById.get(message.id) ?? message;
    });
    const result = [...merged];
    let liveRun: Message[] = [];
    for (const message of currentMessages) {
      if (snapshotIds.has(message.id)) {
        if (liveRun.length > 0) {
          const index = result.findIndex((item) => item.id === message.id);
          if (index >= 0) {
            result.splice(index, 0, ...liveRun);
          } else {
            result.push(...liveRun);
          }
          liveRun = [];
        }
        continue;
      }
      if (liveTouchedAfter(message.id, startVersion)) {
        liveRun.push(message);
      }
    }
    if (liveRun.length > 0) {
      result.push(...liveRun);
    }
    return result;
  };

  const pumpPending = (): Promise<void> | null => {
    const conversationId = pendingReconcileId;
    if (!conversationId) {
      return null;
    }
    if (isInactive(conversationId)) {
      pendingReconcileId = null;
      return null;
    }
    if (deletingIds.has(conversationId)) {
      return null;
    }
    const state = get();
    if (state.loadingMessages) {
      return null;
    }
    if (inFlight) {
      // Pending stays armed until the in-flight fetch settles.
      return null;
    }
    if (
      state.sending ||
      state.streamingMessageId !== null ||
      state.voiceTurnConversationId === conversationId
    ) {
      return null;
    }
    pendingReconcileId = null;
    return fetchSnapshot(conversationId, "reconcile");
  };

  const requestReconcile = (conversationId: string): Promise<void> | null => {
    if (isInactive(conversationId)) {
      return null;
    }
    pendingReconcileId = conversationId;
    return pumpPending();
  };

  const invalidateConversation = (conversationId: string): void => {
    if (pendingReconcileId === conversationId) {
      pendingReconcileId = null;
    }
    if (inFlight?.conversationId === conversationId) {
      fetchSeq += 1;
      inFlight = null;
      set({ historyFetching: false });
    }
  };

  type FetchKind = "load" | "reconcile";

  const fetchSnapshot = async (
    conversationId: string,
    kind: FetchKind,
  ): Promise<void> => {
    if (isInactive(conversationId)) {
      return;
    }
    const seq = ++fetchSeq;
    inFlight = { conversationId, seq };
    set({ historyFetching: true });
    const startVersion = liveMessagesVersion;
    try {
      const conversation = await getBackend().getConversation(conversationId);
      if (fetchSeq !== seq || isInactive(conversationId)) {
        return;
      }
      const current = get();
      const snapshotMessages = conversation.messages.filter(
        (message) => message.role !== "system",
      );
      if (kind === "reconcile") {
        // A newer optimistic send, stream or voice turn must not be overwritten by
        // this reconciliation snapshot; keep it scheduled for a safe terminal.
        if (
          current.sending ||
          current.streamingMessageId !== null ||
          current.voiceTurnConversationId === conversationId
        ) {
          pendingReconcileId = conversationId;
          set((state) => (state.loadingMessages ? { loadingMessages: false } : {}));
          return;
        }
        const liveChanged = liveMessagesVersion !== startVersion;
        const messages = liveChanged
          ? mergeSnapshotMessages(snapshotMessages, current.messages, startVersion)
          : snapshotMessages;
        liveMessagesVersion += 1;
        liveMessageVersions.clear();
        overlappedStreamMessageIds.clear();
        markOverlappedStreams(messages);
        const clearsHistoryBanner =
          historyBannerSeq !== null && historyBannerSeq === errorBannerSeq;
        set({
          messages,
          context: liveChanged
            ? current.context ?? conversation.context ?? null
            : conversation.context ?? null,
          loadingMessages: false,
          historyFetching: false,
          messagesLoaded: true,
          historyError: null,
          ...(clearsHistoryBanner ? errorBanner(null) : {}),
        });
        return;
      }
      const liveChanged = liveMessagesVersion !== startVersion;
      const pendingForId = pendingReconcileId === conversationId;
      if (liveChanged || pendingForId) {
        const messages = mergeSnapshotMessages(
          snapshotMessages,
          current.messages,
          startVersion,
        );
        markOverlappedStreams(messages);
        liveMessagesVersion += 1;
        liveMessageVersions.clear();
        set({
          messages,
          context: current.context ?? conversation.context ?? null,
          loadingMessages: false,
          historyFetching: false,
          messagesLoaded: true,
          historyError: null,
        });
        return;
      }
      markOverlappedStreams(snapshotMessages);
      liveMessagesVersion += 1;
      liveMessageVersions.clear();
      set({
        messages: snapshotMessages,
        context: conversation.context ?? null,
        loadingMessages: false,
        historyFetching: false,
        messagesLoaded: true,
        historyError: null,
      });
    } catch (error) {
      if (fetchSeq !== seq || isInactive(conversationId)) {
        return;
      }
      const message = errorMessage(error);
      if (kind === "reconcile") {
        if (get().messagesLoaded) {
          set({
            loadingMessages: false,
            historyFetching: false,
            ...errorBanner(message),
          });
        } else {
          set({
            loadingMessages: false,
            historyFetching: false,
            ...errorBanner(message, true),
            historyError: message,
          });
        }
      } else {
        set({
          loadingMessages: false,
          historyFetching: false,
          messagesLoaded: false,
          ...errorBanner(message, true),
          historyError: message,
        });
      }
    } finally {
      if (inFlight?.seq === seq) {
        inFlight = null;
        set({ historyFetching: false });
        void pumpPending();
      }
    }
  };

  return {
    conversations: [],
    deletingConversationIds: [],
    deletedConversationIds: [],
    activeConversationId: null,
    pendingConversationId: null,
    messages: [],
    context: null,
    loadingList: false,
    loadingMessages: false,
    historyFetching: false,
    messagesLoaded: false,
    historyError: null,
    sending: false,
    cancelling: false,
    streamingMessageId: null,
    voiceTurnConversationId: null,
    error: null,
    failedSends: {},

    loadConversations: async () => {
      const requestSeq = ++listRequestSeq;
      set({ loadingList: true });
      try {
        const conversations = (await getBackend().listConversations()).filter(
          (conversation) => !deletedIds.has(conversation.id),
        );
        if (listRequestSeq !== requestSeq) {
          return;
        }
        set({ conversations, loadingList: false });

        const { activeConversationId, pendingConversationId } = get();
        const firstSelectable = conversations.find(
          (conversation) => !deletingIds.has(conversation.id),
        );
        if (!activeConversationId && !pendingConversationId && firstSelectable) {
          // Startup guard: status-only micEnabled must not retarget on load.
          void get().selectConversation(firstSelectable.id, { skipVoiceSync: true });
        }
      } catch (error) {
        if (listRequestSeq !== requestSeq) {
          return;
        }
        set({ loadingList: false, ...errorBanner(errorMessage(error)) });
      }
    },

    selectConversation: async (id, options) => {
      if (deletingIds.has(id) || deletedIds.has(id)) {
        return;
      }
      const selectionSeq = ++selectionRequestSeq;
      selectionTargetId = id;
      const skipVoiceSync =
        Boolean(options?.skipVoiceSync) && !useVoiceStore.getState().busy;
      if (get().activeConversationId === id) {
        if (get().pendingConversationId !== null) {
          set({ pendingConversationId: null });
        }
        if (!skipVoiceSync) {
          const guard = useVoiceStore.getState().guardConversationTarget(id);
          if (guard) {
            let ok = false;
            try {
              ok = await guard;
            } catch (error) {
              if (
                selectionRequestSeq === selectionSeq &&
                !deletingIds.has(id) &&
                !deletedIds.has(id)
              ) {
                set({ ...errorBanner(errorMessage(error)) });
              }
            }
            if (
              selectionRequestSeq !== selectionSeq ||
              deletingIds.has(id) ||
              deletedIds.has(id) ||
              !ok
            ) {
              return;
            }
          }
        }
        if (!get().messagesLoaded && !get().loadingMessages) {
          await get().retryLoadMessages();
        }
        return;
      }
      if (!skipVoiceSync) {
        const guard = useVoiceStore.getState().guardConversationTarget(id);
        if (guard) {
          if (
            deletingIds.has(id) ||
            deletedIds.has(id) ||
            selectionRequestSeq !== selectionSeq
          ) {
            return;
          }
          set({ pendingConversationId: id });
          let ok = false;
          try {
            ok = await guard;
          } catch (error) {
            if (
              selectionRequestSeq === selectionSeq &&
              !deletingIds.has(id) &&
              !deletedIds.has(id)
            ) {
              set({ ...errorBanner(errorMessage(error)) });
            }
          }
          if (
            selectionRequestSeq === selectionSeq &&
            get().pendingConversationId === id
          ) {
            set({ pendingConversationId: null });
          }
          if (
            selectionRequestSeq !== selectionSeq ||
            deletingIds.has(id) ||
            deletedIds.has(id) ||
            !ok
          ) {
            return;
          }
        }
      }
      if (
        selectionRequestSeq !== selectionSeq ||
        deletingIds.has(id) ||
        deletedIds.has(id)
      ) {
        return;
      }
      fetchSeq += 1;
      inFlight = null;
      pendingReconcileId = null;
      liveMessagesVersion += 1;
      liveMessageVersions.clear();
      overlappedStreamMessageIds.clear();
      lastVoiceTranscriptKey = null;
      set({
        activeConversationId: id,
        pendingConversationId: null,
        messages: [],
        messagesLoaded: false,
        historyError: null,
        context: null,
        loadingMessages: true,
        historyFetching: false,
        streamingMessageId: null,
        voiceTurnConversationId: null,
        ...errorBanner(null),
      });
      await fetchSnapshot(id, "load");
    },

    retryLoadMessages: async () => {
      const { activeConversationId, loadingMessages } = get();
      if (
        !activeConversationId ||
        loadingMessages ||
        inFlight !== null ||
        deletingIds.has(activeConversationId) ||
        deletedIds.has(activeConversationId)
      ) {
        return;
      }
      set({ loadingMessages: true, historyError: null, ...errorBanner(null) });
      await fetchSnapshot(activeConversationId, "load");
    },

    createConversation: async () => {
      try {
        const conversation = await getBackend().createConversation("New conversation");
        set((state) => ({
          conversations: [
            {
              id: conversation.id,
              title: conversation.title,
              updatedAt: conversation.updatedAt,
            },
            ...state.conversations,
          ],
        }));
        await get().selectConversation(conversation.id);
      } catch (error) {
        set({ ...errorBanner(errorMessage(error)) });
      }
    },

    deleteConversation: async (id) => {
      if (deletingIds.has(id)) {
        return;
      }
      deletingIds.add(id);
      set((state) => ({
        deletingConversationIds: state.deletingConversationIds.includes(id)
          ? state.deletingConversationIds
          : [...state.deletingConversationIds, id],
      }));

      const activeAtStart = get().activeConversationId;
      const pendingWasTarget = get().pendingConversationId === id;
      const selectionWasTarget = selectionTargetId === id;
      let restorePromise: Promise<boolean> | null = null;
      if (selectionWasTarget || (pendingWasTarget && selectionTargetId === null)) {
        // Invalidate a guarded navigation to this conversation before it can commit.
        selectionRequestSeq += 1;
        selectionTargetId = null;
      }
      if (pendingWasTarget) {
        set({ pendingConversationId: null });
      }
      if (selectionWasTarget || pendingWasTarget) {
        const voice = useVoiceStore.getState();
        if (activeAtStart && activeAtStart !== id) {
          if (voice.micDesired || voice.micEnabled) {
            restorePromise = voice.guardConversationTarget(activeAtStart);
          }
        } else if (!activeAtStart && (voice.micDesired || voice.micEnabled)) {
          restorePromise = voice.disableMic();
        }
      }
      const [deleteResult, restoreResult] = await Promise.allSettled([
        getBackend().deleteConversation(id),
        restorePromise ?? Promise.resolve(true),
      ]);
      if (restorePromise) {
        const restoreOk =
          restoreResult.status === "fulfilled" ? restoreResult.value : false;
        if (!restoreOk) {
          const current = get();
          const voice = useVoiceStore.getState();
          if (
            !current.pendingConversationId &&
            current.activeConversationId === activeAtStart &&
            (voice.micDesired || voice.micEnabled) &&
            voice.conversationId !== activeAtStart &&
            voice.desiredConversationId !== activeAtStart
          ) {
            await voice.disableMic();
          }
        }
      }
      if (deleteResult.status === "rejected") {
        deletingIds.delete(id);
        const banner = errorBanner(errorMessage(deleteResult.reason));
        set((state) => ({
          deletingConversationIds: state.deletingConversationIds.filter(
            (deletingId) => deletingId !== id,
          ),
          ...banner,
        }));
        void pumpPending();
        return;
      }

      // Invalidate list requests that started before the delete.
      listRequestSeq += 1;
      deletedIds.add(id);
      deletingIds.delete(id);
      invalidateConversation(id);
      set((state) => {
        const failedSends = { ...state.failedSends };
        delete failedSends[id];
        return {
          conversations: state.conversations.filter((conversation) => conversation.id !== id),
          loadingList: false,
          deletingConversationIds: state.deletingConversationIds.filter(
            (deletingId) => deletingId !== id,
          ),
          failedSends,
          ...(state.deletedConversationIds.includes(id)
            ? {}
            : { deletedConversationIds: [...state.deletedConversationIds, id] }),
        };
      });

      if (get().activeConversationId === id) {
        const voice = useVoiceStore.getState();
        if (voice.micDesired || voice.micEnabled) {
          await voice.disableMic();
        }
        // A switch started while the mic was turning off owns the target.
        if (get().activeConversationId === id) {
          // Other deletes or list refreshes may have changed the list while waiting.
          const conversations = get().conversations;
          const pendingSelection = get().pendingConversationId;
          const preservePendingSelection =
            pendingSelection !== null &&
            pendingSelection !== id &&
            pendingSelection === selectionTargetId &&
            !deletingIds.has(pendingSelection) &&
            !deletedIds.has(pendingSelection);
          if (!preservePendingSelection) {
            selectionRequestSeq += 1;
            selectionTargetId = null;
          }
          fetchSeq += 1;
          inFlight = null;
          pendingReconcileId = null;
          liveMessagesVersion += 1;
          liveMessageVersions.clear();
          overlappedStreamMessageIds.clear();
          lastVoiceTranscriptKey = null;
          set({
            activeConversationId: null,
            pendingConversationId: preservePendingSelection ? pendingSelection : null,
            messages: [],
            messagesLoaded: false,
            historyError: null,
            context: null,
            loadingMessages: false,
            historyFetching: false,
            streamingMessageId: null,
            voiceTurnConversationId: null,
          });
          if (!preservePendingSelection) {
            const next = conversations.find(
              (conversation) =>
                conversation.id !== id && !deletingIds.has(conversation.id),
            );
            if (next) {
              void get().selectConversation(next.id);
            }
          }
        }
      }
      // The delete invalidated list refreshes started before it, so a newly
      // created conversation may still be unlisted; fetch the list again.
      void get().loadConversations();
    },

    sendMessage: async (text) => {
      const trimmed = text.trim();
      const { activeConversationId, sending, messagesLoaded } = get();
      if (
        !trimmed ||
        !activeConversationId ||
        sending ||
        !messagesLoaded ||
        deletingIds.has(activeConversationId) ||
        deletedIds.has(activeConversationId)
      ) {
        return false;
      }

      const tempId = `temp_${Date.now()}`;
      const optimistic: Message = {
        id: tempId,
        role: "user",
        content: trimmed,
        ...emptyMessageFields(),
        status: "completed",
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
        stats: null,
      };
      markLiveMessage(tempId);
      const clearBanner = errorBanner(null);
      set((state) => {
        const failedSends = { ...state.failedSends };
        delete failedSends[activeConversationId];
        return {
          messages: [...state.messages, optimistic],
          sending: true,
          failedSends,
          ...clearBanner,
        };
      });

      try {
        await getBackend().sendMessage(activeConversationId, trimmed);
        set({ sending: false });
        void get().loadConversations();
        void pumpPending();
        return true;
      } catch (error) {
        // The message was not stored by the backend — drop the optimistic copy.
        liveMessagesVersion += 1;
        liveMessageVersions.delete(tempId);
        const message = errorMessage(error);
        if (isInactive(activeConversationId)) {
          if (deletedIds.has(activeConversationId)) {
            set({ sending: false });
          } else {
            set((state) => ({
              sending: false,
              failedSends: {
                ...state.failedSends,
                [activeConversationId]: {
                  conversationId: activeConversationId,
                  text: trimmed,
                  error: message,
                },
              },
            }));
          }
        } else {
          const banner = errorBanner(message);
          set((state) => ({
            sending: false,
            messages: state.messages.filter((entry) => entry.id !== tempId),
            ...banner,
          }));
        }
        void pumpPending();
        return true;
      }
    },

    cancelGeneration: async () => {
      const { activeConversationId, cancelling } = get();
      if (
        !activeConversationId ||
        cancelling ||
        deletingIds.has(activeConversationId) ||
        deletedIds.has(activeConversationId)
      ) {
        return;
      }
      set({ cancelling: true });
      try {
        // The terminal UI state waits for reply.cancelled instead of assuming it.
        await getBackend().cancelGeneration(activeConversationId);
      } catch (error) {
        if (!isInactive(activeConversationId)) {
          set({ ...errorBanner(errorMessage(error)) });
        }
      } finally {
        set({ cancelling: false });
        void pumpPending();
      }
    },

    applyReplyEvent: (event) => {
      if (isInactive(event.conversationId)) {
        return;
      }

      const terminal =
        event.kind === "done" || event.kind === "failed" || event.kind === "cancelled";
      const isVoiceTurn = get().voiceTurnConversationId === event.conversationId;

      const finishVoiceTurn = (): void => {
        if (!terminal || !isVoiceTurn) {
          return;
        }
        lastVoiceTranscriptKey = null;
        set({ voiceTurnConversationId: null });
        void requestReconcile(event.conversationId);
      };

      const scheduleTerminalReconcile = (): void => {
        if (!terminal) {
          return;
        }
        if (isVoiceTurn) {
          finishVoiceTurn();
          return;
        }
        void pumpPending();
      };

      const reconcileTerminalIfUnloaded = (): void => {
        if (terminal && !get().messagesLoaded) {
          void requestReconcile(event.conversationId);
        }
      };

      const markOverlappedTerminal = (id: string): void => {
        if (overlappedStreamMessageIds.delete(id)) {
          void requestReconcile(event.conversationId);
        }
      };

      // If the stream fails before the first event, messageId may be empty —
      // then show the error without touching the thread.
      if (!event.messageId) {
        set({
          streamingMessageId: null,
          ...(event.kind === "failed" ? errorBanner(event.error) : {}),
        });
        reconcileTerminalIfUnloaded();
        scheduleTerminalReconcile();
        return;
      }

      const messageId = event.messageId;
      const ensureMessage = (messages: Message[]): Message[] =>
        messages.some((message) => message.id === messageId)
          ? messages
          : [
              ...messages,
              {
                id: messageId,
                role: "assistant",
                content: "",
                ...emptyMessageFields(),
                status: "streaming",
                createdAt: new Date().toISOString(),
                updatedAt: new Date().toISOString(),
                stats: null,
              },
            ];

      markLiveMessage(messageId);
      switch (event.kind) {
        case "delta":
          set((state) => ({
            messages: ensureMessage(state.messages).map((message) =>
              message.id === messageId
                ? {
                    ...message,
                    content: message.content + event.delta,
                    status: "streaming",
                    updatedAt: new Date().toISOString(),
                  }
                : message,
            ),
            streamingMessageId: messageId,
          }));
          break;

        case "reasoning":
          set((state) => ({
            messages: ensureMessage(state.messages).map((message) =>
              message.id === messageId
                ? {
                    ...message,
                    reasoning: message.reasoning + event.delta,
                    status: "streaming",
                    updatedAt: new Date().toISOString(),
                  }
                : message,
            ),
            streamingMessageId: messageId,
          }));
          break;

        case "tool":
          set((state) => ({
            messages: ensureMessage(state.messages).map((message) =>
              message.id === messageId
                ? {
                    ...message,
                    toolCalls: message.toolCalls.some((call) => call.id === event.call.id)
                      ? message.toolCalls.map((call) =>
                          call.id === event.call.id ? event.call : call,
                        )
                      : [...message.toolCalls, event.call],
                    status: "streaming",
                    updatedAt: new Date().toISOString(),
                  }
                : message,
            ),
            streamingMessageId: messageId,
          }));
          break;

        case "done":
          set((state) => ({
            messages: ensureMessage(state.messages).map((message) =>
              message.id === messageId
                ? {
                    ...message,
                    content: event.text,
                    status: "completed",
                    stats: event.stats ?? message.stats ?? null,
                  }
                : message,
            ),
            context: contextAfterTerminal(state.context, event.stats),
            streamingMessageId: null,
          }));
          reconcileTerminalIfUnloaded();
          markOverlappedTerminal(messageId);
          void get().loadConversations();
          scheduleTerminalReconcile();
          break;

        case "failed": {
          const banner = errorBanner(event.error);
          set((state) => ({
            messages: ensureMessage(state.messages).map((message) =>
              message.id === messageId
                ? {
                    ...message,
                    toolCalls: settleRunningToolCalls(message.toolCalls, "failed"),
                    status: "failed",
                    stats: event.stats ?? message.stats ?? null,
                  }
                : message,
            ),
            context: contextAfterTerminal(state.context, event.stats),
            streamingMessageId: null,
            ...banner,
          }));
          reconcileTerminalIfUnloaded();
          markOverlappedTerminal(messageId);
          void get().loadConversations();
          scheduleTerminalReconcile();
          break;
        }

        case "cancelled":
          set((state) => ({
            messages: ensureMessage(state.messages).map((message) =>
              message.id === messageId
                ? {
                    ...message,
                    toolCalls: settleRunningToolCalls(message.toolCalls, "cancelled"),
                    status: "cancelled",
                    stats: event.stats ?? message.stats ?? null,
                  }
                : message,
            ),
            context: contextAfterTerminal(state.context, event.stats),
            streamingMessageId: null,
          }));
          reconcileTerminalIfUnloaded();
          markOverlappedTerminal(messageId);
          void get().loadConversations();
          scheduleTerminalReconcile();
          break;
      }
    },

    applyVoiceTranscript: (event) => {
      if (isInactive(event.conversationId)) {
        return;
      }
      const text = event.text.trim();
      if (!text) {
        return;
      }

      const dedupeKey = `${event.conversationId}\u0000${text}`;
      if (
        lastVoiceTranscriptKey === dedupeKey &&
        get().voiceTurnConversationId === event.conversationId
      ) {
        return;
      }
      lastVoiceTranscriptKey = dedupeKey;

      const timestamp = new Date().toISOString();
      const optimisticId = `${VOICE_TEMP_PREFIX}${Date.now()}_${++voiceTempSeq}`;
      const optimistic: Message = {
        id: optimisticId,
        role: "user",
        content: text,
        ...emptyMessageFields(),
        status: "completed",
        createdAt: timestamp,
        updatedAt: timestamp,
        stats: null,
      };
      markLiveMessage(optimisticId);
      set((state) => ({
        messages: [...state.messages, optimistic],
        voiceTurnConversationId: event.conversationId,
      }));
    },

    reconcileConversation: async (conversationId) => {
      await requestReconcile(conversationId);
    },

    handleConversationCreated: async (event) => {
      // ADR-0006: select the new conversation before the async sidebar refresh
      // so a voice.state event for it cannot retarget back to the origin.
      const selection = get().selectConversation(event.conversationId);
      await get().loadConversations();
      await selection;
    },

    dismissError: () => set({ ...errorBanner(null) }),

    clearFailedSend: (conversationId) => {
      if (!get().failedSends[conversationId]) {
        return;
      }
      set((state) => {
        const failedSends = { ...state.failedSends };
        delete failedSends[conversationId];
        return { failedSends };
      });
    },
  };
});

export function selectActiveConversationLocked(state: ChatState): boolean {
  const activeId = state.activeConversationId;
  if (!activeId) {
    return false;
  }
  return (
    state.deletingConversationIds.includes(activeId) ||
    state.deletedConversationIds.includes(activeId)
  );
}
