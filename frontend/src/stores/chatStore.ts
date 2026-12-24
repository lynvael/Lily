import { create } from "zustand";
import {
  getBackend,
  type ContextOccupancy,
  type ConversationCreatedEvent,
  type ConversationSummary,
  type Message,
  type MessageStats,
  type ReplyEventDTO,
  type VoiceTranscriptEvent,
} from "../lib/backend";
import { errorMessage } from "../lib/utils";

const VOICE_TEMP_PREFIX = "temp_voice_";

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

interface ChatState {
  conversations: ConversationSummary[];
  activeConversationId: string | null;
  /** Messages of the active conversation (system messages are not shown). */
  messages: Message[];
  /** Context occupancy of the last assistant reply with stats; null when unknown. */
  context: ContextOccupancy | null;
  loadingList: boolean;
  loadingMessages: boolean;
  sending: boolean;
  cancelling: boolean;
  /** ID of the assistant message currently streaming (null — no stream). */
  streamingMessageId: string | null;
  /** Conversation of the active voice turn (for transcript/reply reconcile). */
  voiceTurnConversationId: string | null;
  error: string | null;

  loadConversations: () => Promise<void>;
  selectConversation: (id: string) => Promise<void>;
  createConversation: () => Promise<void>;
  deleteConversation: (id: string) => Promise<void>;
  sendMessage: (text: string) => Promise<void>;
  cancelGeneration: () => Promise<void>;
  applyReplyEvent: (event: ReplyEventDTO) => void;
  applyVoiceTranscript: (event: VoiceTranscriptEvent) => void;
  reconcileConversation: (conversationId: string) => Promise<void>;
  handleConversationCreated: (event: ConversationCreatedEvent) => Promise<void>;
  dismissError: () => void;
}

export const useChatStore = create<ChatState>()((set, get) => {
  let listRequestSeq = 0;
  let messagesRequestSeq = 0;
  let voiceTempSeq = 0;
  // Dedupe repeated voice.transcript events for the same utterance.
  let lastVoiceTranscriptKey: string | null = null;

  return {
    conversations: [],
    activeConversationId: null,
    messages: [],
    context: null,
    loadingList: false,
    loadingMessages: false,
    sending: false,
    cancelling: false,
    streamingMessageId: null,
    voiceTurnConversationId: null,
    error: null,

    loadConversations: async () => {
      const requestSeq = ++listRequestSeq;
      set({ loadingList: true });
      try {
        const conversations = await getBackend().listConversations();
        if (listRequestSeq !== requestSeq) {
          return;
        }
        set({ conversations, loadingList: false });

        const { activeConversationId } = get();
        if (!activeConversationId && conversations.length > 0) {
          void get().selectConversation(conversations[0].id);
        }
      } catch (error) {
        if (listRequestSeq !== requestSeq) {
          return;
        }
        set({ loadingList: false, error: errorMessage(error) });
      }
    },

    selectConversation: async (id) => {
      if (get().activeConversationId === id) {
        return;
      }
      const requestSeq = ++messagesRequestSeq;
      lastVoiceTranscriptKey = null;
      set({
        activeConversationId: id,
        context: null,
        loadingMessages: true,
        streamingMessageId: null,
        voiceTurnConversationId: null,
        error: null,
      });
      try {
        const conversation = await getBackend().getConversation(id);
        // The user could have switched while the request was in flight.
        if (messagesRequestSeq !== requestSeq || get().activeConversationId !== id) {
          return;
        }
        set({
          messages: conversation.messages.filter((message) => message.role !== "system"),
          context: conversation.context ?? null,
          loadingMessages: false,
        });
      } catch (error) {
        if (messagesRequestSeq !== requestSeq || get().activeConversationId !== id) {
          return;
        }
        set({ loadingMessages: false, error: errorMessage(error) });
      }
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
        set({ error: errorMessage(error) });
      }
    },

    deleteConversation: async (id) => {
      const wasActive = get().activeConversationId === id;
      try {
        await getBackend().deleteConversation(id);
      } catch (error) {
        set({ error: errorMessage(error) });
        return;
      }

      // Invalidate list requests that started before the delete.
      listRequestSeq += 1;
      const conversations = get().conversations.filter((conversation) => conversation.id !== id);
      set({ conversations, loadingList: false });

      if (wasActive) {
        messagesRequestSeq += 1;
        lastVoiceTranscriptKey = null;
        set({
          activeConversationId: null,
          messages: [],
          context: null,
          streamingMessageId: null,
          voiceTurnConversationId: null,
        });
        if (conversations.length > 0) {
          void get().selectConversation(conversations[0].id);
        }
      }
    },

    sendMessage: async (text) => {
      const trimmed = text.trim();
      const { activeConversationId, sending } = get();
      if (!trimmed || !activeConversationId || sending) {
        return;
      }

      const tempId = `temp_${Date.now()}`;
      const optimistic: Message = {
        id: tempId,
        role: "user",
        content: trimmed,
        status: "completed",
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
        stats: null,
      };
      set((state) => ({ messages: [...state.messages, optimistic], sending: true, error: null }));

      try {
        await getBackend().sendMessage(activeConversationId, trimmed);
        set({ sending: false });
        void get().loadConversations();
      } catch (error) {
        // The message was not stored by the backend — drop the optimistic copy.
        set((state) => ({
          sending: false,
          messages: state.messages.filter((message) => message.id !== tempId),
          error: errorMessage(error),
        }));
      }
    },

    cancelGeneration: async () => {
      const { activeConversationId, cancelling } = get();
      if (!activeConversationId || cancelling) {
        return;
      }
      set({ cancelling: true });
      try {
        // The terminal UI state waits for reply.cancelled instead of assuming it.
        await getBackend().cancelGeneration(activeConversationId);
      } catch (error) {
        set({ error: errorMessage(error) });
      } finally {
        set({ cancelling: false });
      }
    },

    applyReplyEvent: (event) => {
      if (event.conversationId !== get().activeConversationId) {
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
        void get().reconcileConversation(event.conversationId);
      };

      // If the stream fails before the first event, messageId may be empty —
      // then show the error without touching the thread.
      if (!event.messageId) {
        set({
          streamingMessageId: null,
          ...(event.kind === "failed" ? { error: event.error } : {}),
        });
        finishVoiceTurn();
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
                status: "streaming",
                createdAt: new Date().toISOString(),
                updatedAt: new Date().toISOString(),
                stats: null,
              },
            ];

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
          void get().loadConversations();
          finishVoiceTurn();
          break;

        case "failed":
          set((state) => ({
            messages: ensureMessage(state.messages).map((message) =>
              message.id === messageId
                ? {
                    ...message,
                    status: "failed",
                    stats: event.stats ?? message.stats ?? null,
                  }
                : message,
            ),
            context: contextAfterTerminal(state.context, event.stats),
            streamingMessageId: null,
            error: event.error,
          }));
          void get().loadConversations();
          finishVoiceTurn();
          break;

        case "cancelled":
          set((state) => ({
            messages: ensureMessage(state.messages).map((message) =>
              message.id === messageId
                ? {
                    ...message,
                    status: "cancelled",
                    stats: event.stats ?? message.stats ?? null,
                  }
                : message,
            ),
            context: contextAfterTerminal(state.context, event.stats),
            streamingMessageId: null,
          }));
          void get().loadConversations();
          finishVoiceTurn();
          break;
      }
    },

    applyVoiceTranscript: (event) => {
      if (event.conversationId !== get().activeConversationId) {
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
      const optimistic: Message = {
        id: `${VOICE_TEMP_PREFIX}${Date.now()}_${++voiceTempSeq}`,
        role: "user",
        content: text,
        status: "completed",
        createdAt: timestamp,
        updatedAt: timestamp,
        stats: null,
      };
      set((state) => ({
        messages: [...state.messages, optimistic],
        voiceTurnConversationId: event.conversationId,
      }));
    },

    reconcileConversation: async (conversationId) => {
      if (get().activeConversationId !== conversationId) {
        return;
      }
      const requestSeq = ++messagesRequestSeq;
      try {
        const conversation = await getBackend().getConversation(conversationId);
        if (messagesRequestSeq !== requestSeq || get().activeConversationId !== conversationId) {
          return;
        }
        // A newer optimistic send or stream must not be overwritten by this
        // reconciliation snapshot; the next terminal event will reload again.
        if (get().sending || get().streamingMessageId !== null) {
          return;
        }
        set({
          messages: conversation.messages.filter((message) => message.role !== "system"),
          context: conversation.context ?? null,
          loadingMessages: false,
        });
      } catch (error) {
        if (messagesRequestSeq !== requestSeq || get().activeConversationId !== conversationId) {
          return;
        }
        set({ error: errorMessage(error) });
      }
    },

    handleConversationCreated: async (event) => {
      // ADR-0006: the model creates a conversation mid-turn; the origin reply
      // keeps streaming in its conversation while the UI selects the new one.
      await get().loadConversations();
      await get().selectConversation(event.conversationId);
    },

    dismissError: () => set({ error: null }),
  };
});
