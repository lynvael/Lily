// Реализация Backend через сгенерированные Wails bindings + события рантайма.
//
// Bindings (`wails3 generate bindings`) лежат в frontend/bindings/:
//   - github.com/lynvael/Lily/internal/ui/chatservice.js
//   - github.com/lynvael/Lily/internal/ui/settingsservice.js
//   - github.com/lynvael/Lily/internal/ui/models.js (JSDoc-типы DTO)
//   - events/index.js (имена событий)
//
// Это JS-модули (не TS), поэтому типы объявлены здесь и зеркалят models.js.
// import.meta.glob не падает, если bindings ещё нет (вернётся пустой объект),
// поэтому файл компилируется и до генерации; после генерации модули
// подхватываются автоматически, менять этот файл не нужно.

import { Events } from "@wailsio/runtime";
import type {
  Backend,
  Conversation,
  ConversationSummary,
  Settings,
  UpdateDefaultModelArgs,
} from "./backend";

interface ChatServiceModule {
  ListConversations(): Promise<ConversationSummary[]>;
  CreateConversation(title: string): Promise<Conversation>;
  GetConversation(id: string): Promise<Conversation>;
  DeleteConversation(id: string): Promise<void>;
  SendMessage(conversationID: string, text: string): Promise<string>;
  CancelGeneration(conversationID: string): Promise<void>;
}

interface SettingsServiceModule {
  GetSettings(): Promise<Settings>;
  UpdateDefaultModel(args: UpdateDefaultModelArgs): Promise<void>;
  SelectSTTProfile(id: string): Promise<void>;
  SelectTTSProfile(id: string): Promise<void>;
}

const chatServiceModules = import.meta.glob<ChatServiceModule>(
  "../../bindings/**/chatservice.js",
);
const settingsServiceModules = import.meta.glob<SettingsServiceModule>(
  "../../bindings/**/settingsservice.js",
);

export function wailsBindingsAvailable(): boolean {
  return (
    Object.keys(chatServiceModules).length > 0 && Object.keys(settingsServiceModules).length > 0
  );
}

let chatServicePromise: Promise<ChatServiceModule> | null = null;
let settingsServicePromise: Promise<SettingsServiceModule> | null = null;

// Загрузчик из import.meta.glob — уже динамический импорт сгенерированного модуля.
function firstLoader<T>(modules: Record<string, () => Promise<T>>, name: string): () => Promise<T> {
  const loader = Object.values(modules)[0];
  if (!loader) {
    throw new Error(`bindings для ${name} не найдены в frontend/bindings`);
  }
  return loader;
}

function loadChatService(): Promise<ChatServiceModule> {
  chatServicePromise ??= firstLoader(chatServiceModules, "ChatService")();
  return chatServicePromise;
}

function loadSettingsService(): Promise<SettingsServiceModule> {
  settingsServicePromise ??= firstLoader(settingsServiceModules, "SettingsService")();
  return settingsServicePromise;
}

// Полезные нагрузки событий (ReplyDeltaPayload и т.п. из models.js);
// имена полей — JSON-теги из internal/ui/dto.go.
interface ReplyDeltaPayload {
  conversationId: string;
  messageId: string;
  delta: string;
}
interface ReplyDonePayload {
  conversationId: string;
  messageId: string;
  text: string;
}
interface ReplyFailedPayload {
  conversationId: string;
  messageId: string;
  error: string;
}
interface ReplyCancelledPayload {
  conversationId: string;
  messageId: string;
}

export function createWailsBackend(): Backend {
  return {
    async listConversations() {
      return (await loadChatService()).ListConversations();
    },

    async createConversation(title) {
      return (await loadChatService()).CreateConversation(title);
    },

    async getConversation(id) {
      return (await loadChatService()).GetConversation(id);
    },

    async deleteConversation(id) {
      await (await loadChatService()).DeleteConversation(id);
    },

    async sendMessage(conversationID, text) {
      return (await loadChatService()).SendMessage(conversationID, text);
    },

    async cancelGeneration(conversationID) {
      await (await loadChatService()).CancelGeneration(conversationID);
    },

    async getSettings() {
      return (await loadSettingsService()).GetSettings();
    },

    async updateDefaultModel(args) {
      await (await loadSettingsService()).UpdateDefaultModel(args);
    },

    onReplyEvent(handler) {
      const offDelta = Events.On("reply.delta", (ev) => {
        const data = ev.data as ReplyDeltaPayload;
        handler({
          kind: "delta",
          conversationId: data.conversationId,
          messageId: data.messageId,
          delta: data.delta,
        });
      });
      const offDone = Events.On("reply.done", (ev) => {
        const data = ev.data as ReplyDonePayload;
        handler({
          kind: "done",
          conversationId: data.conversationId,
          messageId: data.messageId,
          text: data.text,
        });
      });
      const offFailed = Events.On("reply.failed", (ev) => {
        const data = ev.data as ReplyFailedPayload;
        handler({
          kind: "failed",
          conversationId: data.conversationId,
          messageId: data.messageId,
          error: data.error,
        });
      });
      const offCancelled = Events.On("reply.cancelled", (ev) => {
        const data = ev.data as ReplyCancelledPayload;
        handler({
          kind: "cancelled",
          conversationId: data.conversationId,
          messageId: data.messageId,
        });
      });

      return () => {
        offDelta();
        offDone();
        offFailed();
        offCancelled();
      };
    },
  };
}
