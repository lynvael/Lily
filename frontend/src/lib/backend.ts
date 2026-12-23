// Contract UI ↔ Go (Wails bindings + events).
//
// DTO types mirror generated models from
// frontend/bindings/github.com/lynvael/Lily/internal/ui/models.js (checked
// against internal/ui/dto.go). Bindings are JS with JSDoc and are gitignored, so
// types live here and service modules are picked up dynamically
// (see wailsBackend.ts): the project compiles without generated bindings.
//
// Stream events (emitted by Go): reply.delta, reply.done, reply.failed, reply.cancelled.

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

/** LLM profile from the config; contains no secrets. */
export interface LLMProfile {
  id: string;
  model: string;
  endpoint: string;
}

/**
 * Generation params in the GetSettings response: materialized values
 * (backend defaults arrive as numbers, 0 is a real value).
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
 * Generation params in the UpdateDefaultModel request: null/missing →
 * backend default; an explicit value (including 0) is preserved.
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
  /** Empty string = STT/TTS profile not selected. */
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
  /** Starts generation; returns the assistant message ID, deltas arrive via onReplyEvent. */
  sendMessage(conversationID: string, text: string): Promise<string>;
  cancelGeneration(conversationID: string): Promise<void>;
  getSettings(): Promise<Settings>;
  updateDefaultModel(args: UpdateDefaultModelArgs): Promise<void>;
  /** Subscribes to stream events; returns an unsubscribe function. */
  onReplyEvent(handler: (event: ReplyEventDTO) => void): () => void;
}

let instance: Backend | null = null;

/**
 * Single point of backend selection.
 *
 * - bindings are generated and VITE_BACKEND is not mock → Wails backend;
 * - otherwise → in-memory mock (browser development without Go).
 */
export function getBackend(): Backend {
  instance ??= createBackend();
  return instance;
}

function createBackend(): Backend {
  const forced = import.meta.env.VITE_BACKEND;

  if (forced === "wails" && !wailsBindingsAvailable()) {
    throw new Error(
      "VITE_BACKEND=wails, but bindings are not generated: run `wails3 generate bindings`",
    );
  }
  if (forced !== "mock" && wailsBindingsAvailable()) {
    return createWailsBackend();
  }
  return mockBackend;
}
