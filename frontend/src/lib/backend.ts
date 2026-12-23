// Контракт UI ↔ Go (Wails bindings + события).
//
// DTO-типы зеркалят сгенерированные модели из
// frontend/bindings/github.com/lynvael/Lily/internal/ui/models.js (сверено
// с internal/ui/dto.go). Bindings — JS с JSDoc и лежат в .gitignore, поэтому
// типы держим здесь, а модули сервисов подхватываются динамически
// (см. wailsBackend.ts): без сгенерированных bindings проект компилируется.
//
// События стрима (эмитит Go): reply.delta, reply.done, reply.failed, reply.cancelled.

import { createWailsBackend, wailsBindingsAvailable } from "./wailsBackend";
import { mockBackend } from "./mockBackend";

export type MessageRole = "user" | "assistant" | "system";

export type MessageStatus = "pending" | "streaming" | "completed" | "failed" | "cancelled";

export interface Message {
  id: string;
  role: MessageRole;
  content: string;
  status: MessageStatus;
  createdAt: string;
  updatedAt: string;
}

export interface ConversationSummary {
  id: string;
  title: string;
  updatedAt: string;
}

export interface Conversation {
  id: string;
  title: string;
  createdAt: string;
  updatedAt: string;
  messages: Message[];
}

/** Профиль LLM из конфига; секретов не содержит. */
export interface LLMProfile {
  id: string;
  model: string;
  endpoint: string;
}

/**
 * Параметры генерации в ответе GetSettings: материализованные значения
 * (дефолты бэкенда приходят числами, 0 — реальное значение).
 */
export interface GenerationParams {
  temperature: number;
  topP: number;
  topK: number;
  maxTokens: number;
  presencePenalty: number;
  frequencyPenalty: number;
  stop: string[];
  seed: number | null;
}

/**
 * Параметры генерации в запросе UpdateDefaultModel: null/отсутствует →
 * дефолт бэкенда; явное значение (включая 0) сохраняется.
 */
export interface UpdateParams {
  temperature?: number | null;
  topP?: number | null;
  topK?: number | null;
  maxTokens?: number | null;
  presencePenalty?: number | null;
  frequencyPenalty?: number | null;
  stop?: string[] | null;
  seed?: number | null;
}

export interface ModelProfile {
  llmProfileId: string;
  systemPrompt: string;
  params: GenerationParams;
}

export interface Settings {
  defaultModel: ModelProfile;
  /** Пустая строка = профиль STT/TTS не выбран. */
  sttProfile: string;
  ttsProfile: string;
  llmProfiles: LLMProfile[];
}

export interface UpdateDefaultModelArgs {
  llmProfileId: string;
  systemPrompt: string;
  params: UpdateParams;
}

export type ReplyEventDTO =
  | { kind: "delta"; conversationId: string; messageId: string; delta: string }
  | { kind: "done"; conversationId: string; messageId: string; text: string }
  | { kind: "failed"; conversationId: string; messageId: string; error: string }
  | { kind: "cancelled"; conversationId: string; messageId: string };

export interface Backend {
  listConversations(): Promise<ConversationSummary[]>;
  createConversation(title: string): Promise<Conversation>;
  getConversation(id: string): Promise<Conversation>;
  deleteConversation(id: string): Promise<void>;
  /** Запускает генерацию; возвращает ID assistant-сообщения, дельты — через onReplyEvent. */
  sendMessage(conversationID: string, text: string): Promise<string>;
  cancelGeneration(conversationID: string): Promise<void>;
  getSettings(): Promise<Settings>;
  updateDefaultModel(args: UpdateDefaultModelArgs): Promise<void>;
  /** Подписка на события стрима; возвращает функцию отписки. */
  onReplyEvent(handler: (event: ReplyEventDTO) => void): () => void;
}

let instance: Backend | null = null;

/**
 * Единственная точка выбора бэкенда.
 *
 * - bindings сгенерированы и не задан VITE_BACKEND=mock → Wails-бэкенд;
 * - иначе → in-memory мок (разработка в браузере без Go).
 */
export function getBackend(): Backend {
  instance ??= createBackend();
  return instance;
}

function createBackend(): Backend {
  const forced = import.meta.env.VITE_BACKEND;

  if (forced === "wails" && !wailsBindingsAvailable()) {
    throw new Error(
      "VITE_BACKEND=wails, но bindings не сгенерированы: выполните `wails3 generate bindings`",
    );
  }
  if (forced !== "mock" && wailsBindingsAvailable()) {
    return createWailsBackend();
  }
  return mockBackend;
}
