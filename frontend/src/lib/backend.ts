// Contract UI ↔ Go (Wails bindings + events).
//
// DTO types mirror generated models from
// frontend/bindings/github.com/lynvael/Lily/internal/ui/models.js (checked
// against internal/ui/dto.go). Bindings are JS with JSDoc and are gitignored, so
// types live here and service modules are picked up dynamically
// (see wailsBackend.ts): the project compiles without generated bindings.
//
// Events (emitted by Go):
//   reply.delta, reply.done, reply.failed, reply.cancelled;
//   conversation.created;
//   voice.state, voice.transcript, voice.interruption.

import { createWailsBackend, wailsBindingsAvailable } from "./wailsBackend";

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

/** STT/TTS profiles share the shape of an LLM profile (no secrets). */
export type AudioProfile = LLMProfile;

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
  /** Playback volume in [0, 1]; default 1.0. */
  playbackVolume: number;
  /** Free-text TTS voice; empty = engine/profile default. */
  ttsVoice: string;
  /** Voice barge-in during speaking (headphones-first); default false. */
  bargeIn: boolean;
  llmProfiles: LLMProfile[];
  sttProfiles: AudioProfile[];
  ttsProfiles: AudioProfile[];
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

/** Event emitted by the create_conversation app tool. */
export interface ConversationCreatedEvent {
  conversationId: string;
  title: string;
}

export type VoiceState =
  | "idle"
  | "listening"
  | "capturing"
  | "transcribing"
  | "arbitrating"
  | "thinking"
  | "speaking";

export type InterruptionDecision = "yield" | "continue" | "retort";

export interface VoiceStatus {
  state: VoiceState;
  /** False without cgo/audio adapters (server/headless); controls are disabled. */
  available: boolean;
  micEnabled: boolean;
  /** Live playback volume in [0, 1]. */
  volume: number;
}

export interface VoiceStateEvent {
  state: VoiceState;
  sessionId: string;
  conversationId: string;
  micEnabled: boolean;
  error?: string;
}

export interface VoiceTranscriptEvent {
  conversationId: string;
  text: string;
}

export interface VoiceInterruptionEvent {
  sessionId: string;
  conversationId: string;
  decision: InterruptionDecision;
  transcript: string;
  emotion?: string;
  style?: string;
  retort?: string;
}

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
  selectSTTProfile(id: string): Promise<void>;
  selectTTSProfile(id: string): Promise<void>;
  updatePlaybackVolume(volume: number): Promise<void>;
  updateTTSVoice(voice: string): Promise<void>;
  updateBargeIn(enabled: boolean): Promise<void>;
  /** Opens capture/VAD and targets the given conversation (must exist). */
  enableMic(conversationID: string): Promise<void>;
  /** Microphone off only: never cancels the current reply/playback. */
  disableMic(): Promise<void>;
  getVoiceStatus(): Promise<VoiceStatus>;
  /** Live playback volume [0, 1] (applied immediately). */
  setVoiceVolume(volume: number): Promise<void>;
  /** Subscribes to stream events; returns an unsubscribe function. */
  onReplyEvent(handler: (event: ReplyEventDTO) => void): () => void;
  onConversationCreated(handler: (event: ConversationCreatedEvent) => void): () => void;
  onVoiceState(handler: (event: VoiceStateEvent) => void): () => void;
  onVoiceTranscript(handler: (event: VoiceTranscriptEvent) => void): () => void;
  onVoiceInterruption(handler: (event: VoiceInterruptionEvent) => void): () => void;
}

let instance: Backend | null = null;
let initPromise: Promise<Backend> | null = null;

/**
 * Single point of backend selection; runs once at startup before the app
 * renders (main.tsx). The mock is a dynamic import behind a statically
 * replaced condition, so it is excluded from the production bundle.
 *
 * - VITE_BACKEND=wails without bindings → error with a hint;
 * - VITE_BACKEND is not mock and bindings are generated → Wails backend;
 * - VITE_BACKEND=mock or dev server (DEV) → in-memory mock;
 * - production without bindings → error with a hint.
 */
export function initBackend(): Promise<Backend> {
  initPromise ??= createBackend().then((backend) => {
    instance = backend;
    return backend;
  });
  return initPromise;
}

export function getBackend(): Backend {
  if (!instance) {
    throw new Error("Backend is not initialized: await initBackend() before getBackend()");
  }
  return instance;
}

async function createBackend(): Promise<Backend> {
  const forced = import.meta.env.VITE_BACKEND;

  if (forced === "wails" && !wailsBindingsAvailable()) {
    throw new Error(
      "VITE_BACKEND=wails, but bindings are not generated: run `wails3 generate bindings`",
    );
  }
  if (forced !== "mock" && wailsBindingsAvailable()) {
    return createWailsBackend();
  }
  if (import.meta.env.DEV || forced === "mock") {
    const { mockBackend } = await import("./mockBackend");
    return mockBackend;
  }
  throw new Error(
    "Wails bindings are not generated: run `wails3 generate bindings` (or set VITE_BACKEND=mock)",
  );
}
