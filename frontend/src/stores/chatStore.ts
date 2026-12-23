import { create } from "zustand";
import {
  getBackend,
  type ConversationSummary,
  type Message,
  type ReplyEventDTO,
} from "../lib/backend";
import { errorMessage } from "../lib/utils";

interface ChatState {
  conversations: ConversationSummary[];
  activeConversationId: string | null;
  /** Сообщения активного диалога (system-сообщения в ленту не попадают). */
  messages: Message[];
  loadingList: boolean;
  loadingMessages: boolean;
  sending: boolean;
  cancelling: boolean;
  /** ID ассистент-сообщения, которое сейчас стримится (null — стрима нет). */
  streamingMessageId: string | null;
  error: string | null;

  loadConversations: () => Promise<void>;
  selectConversation: (id: string) => Promise<void>;
  createConversation: () => Promise<void>;
  deleteConversation: (id: string) => Promise<void>;
  sendMessage: (text: string) => Promise<void>;
  cancelGeneration: () => Promise<void>;
  applyReplyEvent: (event: ReplyEventDTO) => void;
  dismissError: () => void;
}

export const useChatStore = create<ChatState>()((set, get) => ({
  conversations: [],
  activeConversationId: null,
  messages: [],
  loadingList: false,
  loadingMessages: false,
  sending: false,
  cancelling: false,
  streamingMessageId: null,
  error: null,

  loadConversations: async () => {
    set({ loadingList: true });
    try {
      const conversations = await getBackend().listConversations();
      set({ conversations, loadingList: false });

      const { activeConversationId } = get();
      if (!activeConversationId && conversations.length > 0) {
        void get().selectConversation(conversations[0].id);
      }
    } catch (error) {
      set({ loadingList: false, error: errorMessage(error) });
    }
  },

  selectConversation: async (id) => {
    if (get().activeConversationId === id) {
      return;
    }
    set({ activeConversationId: id, loadingMessages: true, streamingMessageId: null, error: null });
    try {
      const conversation = await getBackend().getConversation(id);
      // Пользователь мог переключиться, пока шёл запрос.
      if (get().activeConversationId !== id) {
        return;
      }
      set({
        messages: conversation.messages.filter((message) => message.role !== "system"),
        loadingMessages: false,
      });
    } catch (error) {
      if (get().activeConversationId !== id) {
        return;
      }
      set({ loadingMessages: false, error: errorMessage(error) });
    }
  },

  createConversation: async () => {
    try {
      const conversation = await getBackend().createConversation("Новый диалог");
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

    const conversations = get().conversations.filter((conversation) => conversation.id !== id);
    set({ conversations });

    if (wasActive) {
      set({ activeConversationId: null, messages: [], streamingMessageId: null });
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
    };
    set((state) => ({ messages: [...state.messages, optimistic], sending: true, error: null }));

    try {
      await getBackend().sendMessage(activeConversationId, trimmed);
      set({ sending: false });
      void get().loadConversations();
    } catch (error) {
      // Сообщение не сохранено на бэкенде — убираем оптимистичную копию.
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
      // Терминальное состояние UI дождётся события reply.cancelled, не своего предположения.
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

    // При сбое стрима до первого события messageId может быть пустым —
    // тогда показываем ошибку, не трогая ленту.
    if (!event.messageId) {
      set({
        streamingMessageId: null,
        ...(event.kind === "failed" ? { error: event.error } : {}),
      });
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
              ? { ...message, content: event.text, status: "completed" }
              : message,
          ),
          streamingMessageId: null,
        }));
        void get().loadConversations();
        break;

      case "failed":
        set((state) => ({
          messages: ensureMessage(state.messages).map((message) =>
            message.id === messageId ? { ...message, status: "failed" } : message,
          ),
          streamingMessageId: null,
          error: event.error,
        }));
        void get().loadConversations();
        break;

      case "cancelled":
        set((state) => ({
          messages: ensureMessage(state.messages).map((message) =>
            message.id === messageId ? { ...message, status: "cancelled" } : message,
          ),
          streamingMessageId: null,
        }));
        void get().loadConversations();
        break;
    }
  },

  dismissError: () => set({ error: null }),
}));
