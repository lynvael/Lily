import { create } from "zustand";
import {
  getBackend,
  type ContextOccupancy,
  type ConversationCreatedEvent,
  type ConversationSummary,
  type Message,
  type ReplyEventDTO,
  type VoiceTranscriptEvent,
} from "../lib/backend";
import { errorMessage } from "../lib/utils";
import { uiFailureFrom, type UiFailure } from "../lib/uiFailure";
import {
  applyReplyEventToMessages,
  contextAfterTerminal,
  emptyMessageFields,
} from "./replyEvent";
import { chatVoice } from "./chatVoice";
import {
  isStaleMovedReplyEvent,
  mergeSnapshotMessages,
  moveActivationView,
  planConversationMove,
  snapshotLoadFailure,
  streamingAssistantId,
} from "./chatMove";
import {
  removeConversationDraft,
  resolveFailedSend,
  restoreConversationDraft,
  restoreFailedSendOnActivation,
  setConversationDraft,
  type ConversationDrafts,
  type StoredFailedSend,
} from "./chatDrafts";
import {
  applyReplyEventToGenerating,
  clearGenerating,
  describeGeneratingChange,
  isGenerating,
  markGenerating,
  transferGenerating,
} from "./backgroundGeneration";
import {
  movedReplyMessageIds,
  recordReplyFailure,
  removeConversationReplyFailures,
  transferReplyFailures,
  type ReplyFailures,
} from "./replyFailures";
import {
  createBannerTracking,
  isBannerOwnedBy,
  trackBanner,
  type BannerOwner,
} from "./bannerError";
import { validateConversationTitle } from "../lib/conversationTitle";
import {
  applyConversationRename,
  reconcileConversationRenames,
  type PendingConversationRename,
} from "./conversationRename";

const VOICE_TEMP_PREFIX = "temp_voice_";

/** A send whose RPC failed after the user left (or while deleting) its conversation. */
export type FailedSend = StoredFailedSend;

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
  /** Conversations with an active or pending reply, including the active one. */
  generatingConversationIds: string[];
  /** Latest polite announcement of a background generation state change. */
  generationAnnouncement: { seq: number; text: string } | null;
  /** Conversation of the active voice turn (for transcript/reply reconcile). */
  voiceTurnConversationId: string | null;
  /** Chat banner failure (errors not tied to a message). */
  error: UiFailure | null;
  /** Session-only reply diagnostics keyed by assistant message id. */
  replyFailures: ReplyFailures;
  /** Failed sends retained per conversation until dismissed or resubmitted. */
  failedSends: Record<string, FailedSend>;
  /** Session-only composer drafts keyed by conversation id. */
  drafts: ConversationDrafts;

  loadConversations: () => Promise<void>;
  selectConversation: (
    id: string,
    options?: { skipVoiceSync?: boolean },
  ) => Promise<void>;
  retryLoadMessages: () => Promise<void>;
  createConversation: () => Promise<void>;
  /** Resolves false when refused, invalid or the backend rename failed. */
  renameConversation: (id: string, title: string) => Promise<boolean>;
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
  setDraft: (conversationId: string, text: string) => void;
  /** Restores text only when the conversation's draft is empty; returns whether it wrote. */
  restoreDraft: (conversationId: string, text: string) => boolean;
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
  const handledMoveDestinations = new Set<string>();
  // Reply ID → origin conversation; late events with the origin owner are stale.
  const movedReplyOrigins = new Map<string, string>();
  // Reply IDs that already received their single terminal event.
  const settledReplyMessageIds = new Set<string>();
  // Identity of the current error banner: a successful reload clears only the
  // banner it recovered from, never a newer unrelated error.
  let bannerTracking = createBannerTracking();
  let generationAnnouncementSeq = 0;
  // Locally completed renames still waiting for a list response to include them.
  const pendingConversationRenames = new Map<string, PendingConversationRename>();

  const titleOfConversation = (id: string): string | undefined =>
    get().conversations.find((conversation) => conversation.id === id)?.title;

  const announceGenerating = (ids: string[]): void => {
    const text = describeGeneratingChange([], ids, titleOfConversation);
    if (text === null) {
      return;
    }
    generationAnnouncementSeq += 1;
    set({
      generationAnnouncement: { seq: generationAnnouncementSeq, text },
    });
  };

  const setGenerating = (next: string[], announce: boolean): void => {
    const previous = get().generatingConversationIds;
    if (next === previous) {
      return;
    }
    const patch: {
      generatingConversationIds: string[];
      generationAnnouncement?: { seq: number; text: string };
    } = { generatingConversationIds: next };
    if (announce) {
      const text = describeGeneratingChange(previous, next, titleOfConversation);
      if (text !== null) {
        generationAnnouncementSeq += 1;
        patch.generationAnnouncement = { seq: generationAnnouncementSeq, text };
      }
    }
    set(patch);
  };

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

  const touchedAfter = (startVersion: number) => (id: string): boolean =>
    liveTouchedAfter(id, startVersion);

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
          ? mergeSnapshotMessages(snapshotMessages, current.messages, touchedAfter(startVersion))
          : snapshotMessages;
        liveMessagesVersion += 1;
        liveMessageVersions.clear();
        overlappedStreamMessageIds.clear();
        markOverlappedStreams(messages);
        set({
          messages,
          context: liveChanged
            ? current.context ?? conversation.context ?? null
            : conversation.context ?? null,
          streamingMessageId: streamingAssistantId(messages),
          loadingMessages: false,
          historyFetching: false,
          messagesLoaded: true,
          historyError: null,
          ...clearOwnedBanner("history"),
        });
        return;
      }
      const liveChanged = liveMessagesVersion !== startVersion;
      const pendingForId = pendingReconcileId === conversationId;
      if (liveChanged || pendingForId) {
        const messages = mergeSnapshotMessages(
          snapshotMessages,
          current.messages,
          touchedAfter(startVersion),
        );
        markOverlappedStreams(messages);
        liveMessagesVersion += 1;
        liveMessageVersions.clear();
        set({
          messages,
          context: current.context ?? conversation.context ?? null,
          streamingMessageId: current.streamingMessageId ?? streamingAssistantId(messages),
          loadingMessages: false,
          historyFetching: false,
          messagesLoaded: true,
          historyError: null,
          ...clearOwnedBanner("history"),
        });
        return;
      }
      markOverlappedStreams(snapshotMessages);
      liveMessagesVersion += 1;
      liveMessageVersions.clear();
      set({
        messages: snapshotMessages,
        context: conversation.context ?? null,
        streamingMessageId: streamingAssistantId(snapshotMessages),
        loadingMessages: false,
        historyFetching: false,
        messagesLoaded: true,
        historyError: null,
        ...clearOwnedBanner("history"),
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
            ...errorBanner(uiFailureFrom("history.load", error), "history"),
          });
        } else {
          set({
            loadingMessages: false,
            historyFetching: false,
            historyError: message,
          });
        }
      } else {
        const current = get();
        const failure = snapshotLoadFailure(
          { messages: current.messages, messagesLoaded: current.messagesLoaded },
          message,
        );
        set({
          messages: failure.messages,
          loadingMessages: false,
          historyFetching: false,
          messagesLoaded: failure.messagesLoaded,
          historyError: failure.historyError,
          ...(failure.historyError === null
            ? errorBanner(uiFailureFrom("history.load", error), "history")
            : {}),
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
    generatingConversationIds: [],
    generationAnnouncement: null,
    voiceTurnConversationId: null,
    error: null,
    replyFailures: {},
    failedSends: {},
    drafts: {},

    loadConversations: async () => {
      const requestSeq = ++listRequestSeq;
      set({ loadingList: true });
      try {
        const listed = (await getBackend().listConversations()).filter(
          (conversation) => !deletedIds.has(conversation.id),
        );
        if (listRequestSeq !== requestSeq) {
          return;
        }
        const reconciled = reconcileConversationRenames(
          listed,
          pendingConversationRenames,
        );
        for (const settledId of reconciled.settledIds) {
          pendingConversationRenames.delete(settledId);
        }
        const conversations = reconciled.conversations;
        set({
          conversations,
          loadingList: false,
          ...clearOwnedBanner("conversation-list"),
        });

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
        set({
          loadingList: false,
          ...errorBanner(
            uiFailureFrom("conversation.list", error),
            "conversation-list",
          ),
        });
      }
    },

    selectConversation: async (id, options) => {
      if (deletingIds.has(id) || deletedIds.has(id)) {
        return;
      }
      const selectionSeq = ++selectionRequestSeq;
      selectionTargetId = id;
      const skipVoiceSync = chatVoice.shouldSkipGuard(
        Boolean(options?.skipVoiceSync),
      );
      if (get().activeConversationId === id) {
        if (get().pendingConversationId !== null) {
          set({ pendingConversationId: null });
        }
        if (!skipVoiceSync) {
          const guard = chatVoice.guardConversationTarget(id);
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
                set({ ...errorBanner(uiFailureFrom("voice.runtime", error)) });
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
        const guard = chatVoice.guardConversationTarget(id);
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
              set({ ...errorBanner(uiFailureFrom("voice.runtime", error)) });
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
      const previous = get();
      const previousActiveId = previous.activeConversationId;
      const backgroundGeneratingId =
        previousActiveId !== null &&
        previousActiveId !== id &&
        !deletingIds.has(previousActiveId) &&
        !deletedIds.has(previousActiveId) &&
        (previous.streamingMessageId !== null ||
          isGenerating(previous.generatingConversationIds, previousActiveId))
          ? previousActiveId
          : null;
      fetchSeq += 1;
      inFlight = null;
      pendingReconcileId = null;
      liveMessagesVersion += 1;
      liveMessageVersions.clear();
      overlappedStreamMessageIds.clear();
      lastVoiceTranscriptKey = null;
      const banner = errorBanner(null);
      set((state) => {
        const restored = restoreFailedSendOnActivation(
          state.drafts,
          state.failedSends,
          id,
        );
        return {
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
          drafts: restored.drafts,
          failedSends: restored.failedSends,
          ...banner,
        };
      });
      if (backgroundGeneratingId !== null) {
        setGenerating(
          markGenerating(get().generatingConversationIds, backgroundGeneratingId),
          false,
        );
        announceGenerating([backgroundGeneratingId]);
      }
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
      set({ loadingMessages: true, historyError: null });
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
        set({ ...errorBanner(uiFailureFrom("conversation.create", error)) });
      }
    },

    renameConversation: async (id, title) => {
      if (deletingIds.has(id) || deletedIds.has(id)) {
        return false;
      }
      const existing = get().conversations.find((conversation) => conversation.id === id);
      if (!existing) {
        return false;
      }
      const validation = validateConversationTitle(title);
      if (!validation.ok) {
        return false;
      }
      if (validation.title === existing.title) {
        return true;
      }
      try {
        await getBackend().renameConversation(id, validation.title);
      } catch (error) {
        set({ ...errorBanner(uiFailureFrom("conversation.rename", error)) });
        return false;
      }
      if (deletedIds.has(id) || deletingIds.has(id)) {
        return false;
      }
      const updatedAt = new Date().toISOString();
      pendingConversationRenames.set(id, {
        title: validation.title,
        updatedAt,
      });
      set((state) => ({
        conversations: applyConversationRename(
          state.conversations,
          id,
          validation.title,
          updatedAt,
        ),
      }));
      return true;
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
        restorePromise = chatVoice.restoreDeletedTarget(activeAtStart, id);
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
          if (
            !current.pendingConversationId &&
            current.activeConversationId === activeAtStart
          ) {
            const compensation = chatVoice.disableStrayMic(activeAtStart);
            if (compensation) {
              await compensation;
            }
          }
        }
      }
      if (deleteResult.status === "rejected") {
        deletingIds.delete(id);
        const banner = errorBanner(
          uiFailureFrom("conversation.delete", deleteResult.reason),
        );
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
      pendingConversationRenames.delete(id);
      invalidateConversation(id);
      setGenerating(clearGenerating(get().generatingConversationIds, id), false);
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
          replyFailures: removeConversationReplyFailures(state.replyFailures, id),
          drafts: removeConversationDraft(state.drafts, id),
          ...(state.deletedConversationIds.includes(id)
            ? {}
            : { deletedConversationIds: [...state.deletedConversationIds, id] }),
        };
      });

      if (get().activeConversationId === id) {
        const shutdown = chatVoice.shutdownMic();
        if (shutdown) {
          await shutdown;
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
            ...clearOwnedBanner("history"),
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
      setGenerating(markGenerating(get().generatingConversationIds, activeConversationId), false);

      try {
        await getBackend().sendMessage(activeConversationId, trimmed);
        set({ sending: false });
        void get().loadConversations();
        void pumpPending();
        return true;
      } catch (error) {
        // The message was not stored by the backend — drop the optimistic copy.
        setGenerating(clearGenerating(get().generatingConversationIds, activeConversationId), false);
        liveMessagesVersion += 1;
        liveMessageVersions.delete(tempId);
        const message = errorMessage(error);
        const current = get();
        const resolution = resolveFailedSend({
          conversationId: activeConversationId,
          text: trimmed,
          error: message,
          activeConversationId: current.activeConversationId,
          tombstoned: deletedIds.has(activeConversationId),
          drafts: current.drafts,
        });
        if (resolution.kind === "tombstoned") {
          set({ sending: false });
        } else if (resolution.kind === "retained") {
          set((state) => ({
            sending: false,
            failedSends: {
              ...state.failedSends,
              [activeConversationId]: resolution.failedSend,
            },
          }));
        } else {
          const banner = errorBanner(uiFailureFrom("conversation.send", error));
          set((state) => ({
            sending: false,
            messages: state.messages.filter((entry) => entry.id !== tempId),
            drafts: resolution.drafts,
            ...banner,
          }));
        }
        void pumpPending();
        return true;
      }
    },

    cancelGeneration: async () => {
      const { activeConversationId, cancelling, streamingMessageId } = get();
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
        if (streamingMessageId) {
          await getBackend().cancelReply(activeConversationId, streamingMessageId);
        } else {
          await getBackend().cancelGeneration(activeConversationId);
        }
      } catch (error) {
        if (!isInactive(activeConversationId)) {
          set({ ...errorBanner(uiFailureFrom("reply.cancel", error)) });
        }
      } finally {
        set({ cancelling: false });
        void pumpPending();
      }
    },

    applyReplyEvent: (event) => {
      if (
        isStaleMovedReplyEvent(event, movedReplyOrigins) ||
        deletedIds.has(event.conversationId)
      ) {
        return;
      }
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
      if (!lateActivity) {
        setGenerating(applyReplyEventToGenerating(get().generatingConversationIds, event), true);
      }
      if (event.kind === "failed" && event.messageId) {
        const messageId = event.messageId;
        set((state) => {
          const replyFailures = recordReplyFailure(
            state.replyFailures,
            messageId,
            event.conversationId,
            event.error,
          );
          return replyFailures === state.replyFailures ? state : { replyFailures };
        });
      }
      if (isInactive(event.conversationId)) {
        return;
      }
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
          ...(event.kind === "failed"
            ? errorBanner(uiFailureFrom("reply.generate", event.error))
            : {}),
        });
        reconcileTerminalIfUnloaded();
        scheduleTerminalReconcile();
        return;
      }

      const messageId = event.messageId;
      const timestamp = new Date().toISOString();

      markLiveMessage(messageId);
      switch (event.kind) {
        case "delta":
        case "reasoning":
        case "tool":
          set((state) => ({
            messages: applyReplyEventToMessages(state.messages, event, timestamp),
            streamingMessageId: messageId,
          }));
          break;

        case "activity":
          set((state) => {
            const messages = applyReplyEventToMessages(state.messages, event, timestamp);
            const target = messages.find((message) => message.id === messageId);
            const live =
              target?.status === "streaming" || target?.status === "pending";
            return {
              messages,
              streamingMessageId: live ? messageId : state.streamingMessageId,
            };
          });
          break;

        case "done":
        case "failed":
        case "cancelled": {
          set((state) => ({
            messages: applyReplyEventToMessages(state.messages, event, timestamp),
            context: contextAfterTerminal(state.context, event.stats),
            streamingMessageId: null,
          }));
          reconcileTerminalIfUnloaded();
          markOverlappedTerminal(messageId);
          void get().loadConversations();
          scheduleTerminalReconcile();
          break;
        }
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
      const state = get();
      const plan = planConversationMove(
        {
          activeConversationId: state.activeConversationId,
          pendingConversationId: state.pendingConversationId,
          selectionTargetId,
          voiceTurnConversationId: state.voiceTurnConversationId,
          conversations: state.conversations,
          failedSends: state.failedSends,
        },
        event,
        {
          seenDestinationIds: handledMoveDestinations,
          now: new Date().toISOString(),
        },
      );
      if (plan.kind === "not-move") {
        // Legacy create event without move metadata: select the new conversation
        // before the sidebar refresh so a voice.state event cannot retarget back.
        const selection = get().selectConversation(event.conversationId);
        await get().loadConversations();
        await selection;
        return;
      }
      if (plan.kind === "duplicate") {
        return;
      }

      handledMoveDestinations.add(plan.destinationId);
      const movedIds = new Set(movedReplyMessageIds(event));
      if (event.messageId && plan.originId) {
        movedReplyOrigins.set(event.messageId, plan.originId);
      }
      if (plan.tombstoneOriginId) {
        deletedIds.add(plan.tombstoneOriginId);
        pendingConversationRenames.delete(plan.tombstoneOriginId);
      }
      setGenerating(
        transferGenerating(
          get().generatingConversationIds,
          plan.originId,
          plan.destinationId,
        ),
        false,
      );

      if (plan.activatesDestination) {
        selectionRequestSeq += 1;
        selectionTargetId = plan.destinationId;
        fetchSeq += 1;
        inFlight = null;
        pendingReconcileId = null;
        const snapshot = plan.messages;
        if (snapshot !== null) {
          liveMessagesVersion += 1;
          liveMessageVersions.clear();
          overlappedStreamMessageIds.clear();
          lastVoiceTranscriptKey = null;
        }
        set((current) => {
          const view = moveActivationView(
            {
              messages: current.messages,
              streamingMessageId: current.streamingMessageId,
            },
            plan,
          );
          const draftsAfterTombstone = plan.tombstoneOriginId
            ? removeConversationDraft(current.drafts, plan.tombstoneOriginId)
            : current.drafts;
          const restored = restoreFailedSendOnActivation(
            draftsAfterTombstone,
            plan.failedSends,
            plan.destinationId,
          );
          return {
            activeConversationId: plan.destinationId,
            pendingConversationId: plan.pendingConversationId,
            conversations: plan.conversations,
            failedSends: restored.failedSends,
            drafts: restored.drafts,
            deletedConversationIds:
              plan.tombstoneOriginId &&
              !current.deletedConversationIds.includes(plan.tombstoneOriginId)
                ? [...current.deletedConversationIds, plan.tombstoneOriginId]
                : current.deletedConversationIds,
            replyFailures: transferReplyFailures(current.replyFailures, {
              originId: plan.originId,
              destinationId: plan.destinationId,
              movedMessageIds: movedIds,
              originDeleted: plan.tombstoneOriginId !== null,
            }),
            voiceTurnConversationId: plan.voiceTurnConversationId,
            messages: view.messages,
            context: null,
            messagesLoaded: view.messagesLoaded,
            loadingMessages: view.loadingMessages,
            historyFetching: false,
            historyError: null,
            streamingMessageId: view.streamingMessageId,
            ...errorBanner(null),
          };
        });
        if (snapshot === null) {
          // The voice move carries no snapshot: keep the live prefix and
          // optimistic batch visible, then merge the destination history.
          void fetchSnapshot(plan.destinationId, "load");
          void requestReconcile(plan.destinationId);
        } else {
          // The snapshot is the transfer-boundary prefix; reconcile once the
          // reply/voice turn settles through the single-fetch scheduler.
          void requestReconcile(plan.destinationId);
        }
        const guard = plan.originId
          ? chatVoice.transferConversationTarget(plan.originId, plan.destinationId)
          : null;
        const reload = get().loadConversations();
        if (guard) {
          try {
            await guard;
          } catch (error) {
            if (
              get().activeConversationId === plan.destinationId &&
              !deletedIds.has(plan.destinationId)
            ) {
              set({ ...errorBanner(uiFailureFrom("voice.runtime", error)) });
            }
          }
        }
        await reload;
        return;
      }

      if (plan.tombstoneOriginId) {
        invalidateConversation(plan.tombstoneOriginId);
      }
      if (plan.invalidateSelection) {
        selectionRequestSeq += 1;
        selectionTargetId = plan.navigationTargetId;
      }
      set((current) => ({
        conversations: plan.conversations,
        failedSends: plan.failedSends,
        drafts: plan.tombstoneOriginId
          ? removeConversationDraft(current.drafts, plan.tombstoneOriginId)
          : current.drafts,
        replyFailures: transferReplyFailures(current.replyFailures, {
          originId: plan.originId,
          destinationId: plan.destinationId,
          movedMessageIds: movedIds,
          originDeleted: plan.tombstoneOriginId !== null,
        }),
        deletedConversationIds:
          plan.tombstoneOriginId &&
          !current.deletedConversationIds.includes(plan.tombstoneOriginId)
            ? [...current.deletedConversationIds, plan.tombstoneOriginId]
            : current.deletedConversationIds,
        pendingConversationId: plan.pendingConversationId,
        voiceTurnConversationId: plan.voiceTurnConversationId,
      }));
      await get().loadConversations();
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

    setDraft: (conversationId, text) => {
      if (deletedIds.has(conversationId)) {
        return;
      }
      set((state) => {
        const drafts = setConversationDraft(state.drafts, conversationId, text);
        return drafts === state.drafts ? state : { drafts };
      });
    },

    restoreDraft: (conversationId, text) => {
      if (deletedIds.has(conversationId)) {
        return false;
      }
      const current = get().drafts;
      const drafts = restoreConversationDraft(current, conversationId, text);
      if (drafts === current) {
        return false;
      }
      set({ drafts });
      return true;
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
