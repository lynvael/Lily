// Contract UI ↔ Go (Wails bindings + events).
//
// DTO types mirror generated models from
// frontend/bindings/github.com/lynvael/Lily/internal/ui/models.js (checked
// against internal/ui/dto.go). Bindings are JS with JSDoc and are gitignored, so
// types live here and service modules are picked up dynamically
// (see wailsBackend.ts): the project compiles without generated bindings.
//
// Events (emitted by Go):
//   reply.started, reply.delta, reply.reasoning, reply.tool, reply.activity,
//   reply.done, reply.failed, reply.cancelled;
//   voice.state, voice.draft, voice.transcript, voice.interruption, voice.micLevel.

import { createWailsBackend, wailsBindingsAvailable } from "./wailsBackend";

export type MessageRole = "user" | "assistant" | "system";

export type MessageStatus = "pending" | "streaming" | "completed" | "failed" | "cancelled";

/** Provider-reported token usage of one reply (cached, cache write and reasoning are subsets). */
export interface TokenStats {
  prompt: number;
  completion: number;
  total: number;
  cachedPrompt: number;
  cacheWrite: number;
  reasoning: number;
}

/** Estimated cost split of one reply (micro-USD); present only when costMicros is present. */
export interface CostBreakdown {
  inputMicros?: number;
  cachedMicros?: number;
  cacheWriteMicros?: number;
  outputMicros?: number;
}

/** One executed step of an assistant reply (model call or tool call). */
export interface ReplyStepStats {
  kind: "model" | "tool" | string;
  tool?: string;
  failed?: boolean;
  durationMs: number;
  ttftMs?: number;
  tokens?: TokenStats;
}

/** Tool calls of a reply aggregated by tool name. */
export interface ToolCallStats {
  name: string;
  count: number;
  failed: number;
  totalMs: number;
}

/**
 * Per-reply statistics snapshot (message_stats), mirroring the Go DTO.
 * Pointer fields are omitted when unknown/unpriced.
 */
export interface MessageStats {
  model: string;
  profileId: string;
  tokens?: TokenStats;
  costMicros?: number;
  costBreakdown?: CostBreakdown;
  ttftMs?: number;
  modelMs: number;
  toolMs: number;
  decodeMs: number;
  wallMs: number;
  decodeTokensPerSecond?: number;
  contextWindow: number;
  contextTokens?: number;
  steps: ReplyStepStats[];
  toolCalls: ToolCallStats[];
}

/** Context-window occupancy of the last assistant reply with stats; windowTokens 0 = unset. */
export interface ContextOccupancy {
  usedTokens: number;
  windowTokens: number;
}

/** Page direction accepted by GetHistory/GetUsageMessages. */
export type PageDirection = "older" | "newer";

/** One keyset page of the single dialogue, chronological within the page. */
export interface HistoryPage {
  messages: Message[];
  /** Opaque cursor for the next page in that direction; empty means none. */
  olderCursor: string;
  newerCursor: string;
  context: ContextOccupancy | null;
}

/** Lifecycle state of one recorded tool call. */
export type ToolCallStatus = "running" | "completed" | "failed" | "cancelled";

/** One recorded tool call of an assistant message. */
export interface MessageToolCall {
  id: string;
  name: string;
  /** Raw JSON text of the tool arguments. */
  arguments: string;
  /** Raw JSON text of the tool result; absent while running or when empty. */
  result?: string;
  status: ToolCallStatus;
  isError?: boolean;
  durationMs: number;
  truncated?: boolean;
}

/** UTF-8 byte range into the canonical message content or reasoning text. */
export interface MessageActivityRange {
  source: "text" | "reasoning" | string;
  start: number;
  end: number;
}

/** Observed timing of an activity entry or round; absent fields are unknown. */
export interface MessageActivityTiming {
  startedAt?: string;
  endedAt?: string;
  durationMs?: number;
}

/** Optional trusted semantic metadata (open vocabulary, never provider payload). */
export interface MessageActivityMetadata {
  kind?: string;
  label?: string;
  icon?: string;
  group?: string;
}

/** One ordered entry of the versioned activity index. */
export interface MessageActivityEntry {
  id: string;
  kind: string;
  round: number;
  placement: string;
  range?: MessageActivityRange;
  timing?: MessageActivityTiming;
  metadata?: MessageActivityMetadata;
}

/** One observed technical round and its boundary. */
export interface MessageActivityRound {
  number: number;
  boundary: string;
  timing?: MessageActivityTiming;
}

/** Versioned ordered activity index of an assistant message. */
export interface MessageActivity {
  version: number;
  entries: MessageActivityEntry[];
  rounds: MessageActivityRound[];
}

export interface Message {
  id: string;
  role: MessageRole;
  content: string;
  reasoning: string;
  toolCalls: MessageToolCall[];
  status: MessageStatus;
  createdAt: string;
  updatedAt: string;
  stats: MessageStats | null;
  /** Absent on legacy messages without an activity index. */
  activity?: MessageActivity;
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
  /** Empty string = no voice interruption arbiter (immediate yield). */
  arbiterProfileId: string;
  /** Custom arbiter system prompt; empty = backend built-in prompt. */
  arbiterSystemPrompt: string;
  /** Read-only built-in arbiter prompt provided by the backend. */
  arbiterDefaultPrompt: string;
  /** Custom retort instruction appended to the main LLM system prompt; empty = built-in. */
  arbiterRetortPrompt: string;
  /** Read-only built-in retort prompt provided by the backend. */
  arbiterRetortDefaultPrompt: string;
  /** Playback volume in [0, 1]; default 1.0. */
  playbackVolume: number;
  /** Free-text TTS voice; empty = engine/profile default. */
  ttsVoice: string;
  /** Voice barge-in during speaking (hands-free; echo cancellation); default true. */
  bargeIn: boolean;
  /** Noise suppression on the mic path (background noise and residual echo); default true. */
  noiseSuppression: boolean;
  /** Noise suppression level in dB (integer 0–40, default 15); higher = stronger. */
  noiseSuppressionDb: number;
  /** Microphone speech sensitivity threshold in dBFS (integer -80–0, default -50); lower detects quieter speech. */
  micSensitivityDb: number;
  /** Silence after speech before a dictation fragment is queued for recognition, in ms (default 200). */
  fragmentSilenceMs: number;
  /** Silence after speech before the whole voice draft is sent automatically, in ms (default 2500, >= fragmentSilenceMs). */
  sendSilenceMs: number;
  /** TTS phrase soft limit in runes (integer 20–1000, default 120). */
  ttsPhraseLimitRunes: number;
  /** Send saved reasoning back to the model in the dialogue history; default true. */
  preserveThinking: boolean;
  /** Microphone capture switch; default true. */
  microphoneEnabled: boolean;
  /** Lily's spoken replies switch; default true. */
  lilyVoiceEnabled: boolean;
  /** Audio input device ID; empty = system default. */
  audioInputDevice: string;
  /** Audio output device ID; empty = system default. */
  audioOutputDevice: string;
}

export type EngineType = "llm" | "stt" | "tts" | "decision";

export type ParamKind = "string" | "number" | "integer" | "boolean" | "enum";

export interface ParamOption {
  value: string;
  label: string;
}

/** Schema of one engine-specific profile parameter. */
export interface ParamSpec {
  key: string;
  label: string;
  help: string;
  kind: ParamKind;
  required: boolean;
  default?: unknown;
  enum?: ParamOption[];
  min?: number;
  max?: number;
  step?: number;
}

/** Static engine capabilities declared by the backend descriptor. */
export interface EngineCapabilities {
  streaming: boolean;
  languages: string[];
  voices: string[];
  sampleRates: number[];
  formats: string[];
  soundTags: string[];
  maxContextTokens: number;
}

/** Descriptor of a registered engine (no secrets). */
export interface EngineDescriptor {
  id: string;
  type: EngineType | string;
  displayName: string;
  description: string;
  capabilities: EngineCapabilities;
  params: ParamSpec[];
}

/** Configured engine profile with derived secret metadata (never the secret value). */
export interface EngineProfile {
  id: string;
  type: EngineType | string;
  engine: string;
  endpoint: string;
  model: string;
  /** Derived read-only key name: LILY_<TYPE>_<ID>. */
  secretRef: string;
  hasSecret: boolean;
  /** Effective source: "env" | "keyring" | "dotenv" | "none". */
  secretSource: string;
  keyringStored: boolean;
  keyringAvailable: boolean;
  params: Record<string, unknown>;
}

export interface ProfileInput {
  id: string;
  type: EngineType | string;
  engine: string;
  endpoint: string;
  model: string;
  params: Record<string, unknown>;
}

export interface ProfilesSnapshot {
  profiles: EngineProfile[];
  engines: EngineDescriptor[];
  /** OS keyring reachability, even when no profiles exist yet. */
  keyringAvailable: boolean;
}

export interface SecretStatus {
  ref: string;
  hasSecret: boolean;
  /** Effective source: "env" | "keyring" | "dotenv" | "none". */
  source: string;
  keyringStored: boolean;
  keyringAvailable: boolean;
}

export interface UpdateDefaultModelArgs {
  llmProfileId: string;
  systemPrompt: string;
  params: UpdateParams;
}

/** Known MCP server states; the backend may add more, so treat status as open text. */
export type MCPServerStatus =
  | "invalid"
  | "untrusted"
  | "disabled"
  | "connecting"
  | "connected"
  | "error";

/** Secret-free MCP configuration summary: only env/header key names are exposed. */
export interface MCPServerDescription {
  command: string;
  args: string[];
  envKeys: string[];
  url: string;
  headerKeys: string[];
}

export interface MCPTool {
  id: string;
  name: string;
  title?: string;
  description?: string;
  enabled: boolean;
  available: boolean;
}

export interface MCPServer {
  id: string;
  type: string;
  status: MCPServerStatus | string;
  enabled: boolean;
  trusted: boolean;
  active: boolean;
  fingerprint?: string;
  description: MCPServerDescription;
  tools: MCPTool[];
  error?: string;
  configError?: string;
}

export interface MCPSnapshot {
  reloadError?: string;
  servers: MCPServer[];
}

export interface SystemInstruction {
  id: string;
  name: string;
  content: string;
  enabled: boolean;
}

export type ReplyEventDTO =
  | { kind: "started"; messageId: string }
  | { kind: "delta"; messageId: string; delta: string }
  | { kind: "reasoning"; messageId: string; delta: string }
  | { kind: "tool"; messageId: string; call: MessageToolCall }
  | {
      kind: "activity";
      messageId: string;
      entries?: MessageActivityEntry[];
      rounds?: MessageActivityRound[];
    }
  | {
      kind: "done";
      messageId: string;
      text: string;
      stats?: MessageStats;
    }
  | {
      kind: "failed";
      messageId: string;
      error: string;
      stats?: MessageStats;
    }
  | {
      kind: "cancelled";
      messageId: string;
      stats?: MessageStats;
    };

export type VoiceState =
  | "idle"
  | "listening"
  | "capturing"
  | "transcribing"
  | "arbitrating"
  | "thinking"
  | "speaking";

export type InterruptionDecision = "yield" | "continue" | "retort" | "silence";

export type VoiceDraftStatus = "idle" | "capturing" | "transcribing" | "recoverable";

/** Go-owned continuous dictation draft snapshot (read-only preview in the UI). */
export interface VoiceDraft {
  /** Monotonic version; events with version <= lastAppliedVersion are ignored. */
  version: number;
  status: VoiceDraftStatus;
  /** Combined finalized fragments joined by single spaces. */
  text: string;
  /** Go-authoritative ms until auto-send (0 when not counting). */
  countdownMs: number;
  /** True while automatic submission is armed. */
  autoSend: boolean;
  /** True when text is retained for manual recovery (auto-send off). */
  recoverable: boolean;
  /** Accepted fragments not yet recognized (queued + in flight). */
  pendingFragments: number;
  /** Generic error label, never user content. */
  error?: string;
}

export interface VoiceStatus {
  state: VoiceState;
  /** False without cgo/audio adapters (server/headless); controls are disabled. */
  available: boolean;
  micEnabled: boolean;
  /** Assistant message whose speech is currently playing; empty when none. */
  playbackMessageId: string;
  /** Live playback volume in [0, 1]. */
  volume: number;
  draft: VoiceDraft;
}

export interface VoiceStateEvent {
  state: VoiceState;
  sessionId: string;
  micEnabled: boolean;
  /** Assistant message whose speech is currently playing; empty when none. */
  playbackMessageId: string;
  error?: string;
}

export interface VoiceTranscriptEvent {
  text: string;
}

export interface VoiceInterruptionEvent {
  sessionId: string;
  decision: InterruptionDecision;
  transcript: string;
}

export interface AudioDevice {
  id: string;
  name: string;
  isDefault: boolean;
}

export interface AudioDevices {
  available: boolean;
  inputs: AudioDevice[];
  outputs: AudioDevice[];
}

export interface VoiceMicLevelEvent {
  level: number;
  /** Measured input level in dBFS (-80..0) when reported. */
  inputDbfs?: number;
  /** True after echo cancellation; false = raw input preview. */
  processed?: boolean;
  error?: string;
}

/** A distinct (kind, profileId, model) snapshot present in a dialogue's records. */
export interface ModelRef {
  kind: string;
  profileId: string;
  model: string;
}

/** Cost estimate summary; costMicros absent = nothing priced. */
export interface CostSummary {
  costMicros?: number;
  pricedCalls: number;
  unpricedCalls: number;
}

/** Dialogue-wide aggregates across all metered calls. */
export interface OverallUsage {
  models: ModelRef[];
  llmTokens: TokenStats;
  llmTokensKnown: boolean;
  llmCalls: number;
  decodeTokensPerSecond?: number;
  avgTtftMs?: number;
  llmMs: number;
  decisionCalls: number;
  decisionTokens: TokenStats;
  decisionTokensKnown: boolean;
  decisionMs: number;
  toolCalls: number;
  toolFailed: number;
  toolMs: number;
  sttRequests: number;
  sttFailed: number;
  sttMs: number;
  audioInMs: number;
  ttsPhrases: number;
  ttsFailed: number;
  ttsMs: number;
  charsIn: number;
  audioOutMs: number;
  ttftTtsMs?: number;
  failedCalls: number;
  cancelledCalls: number;
  cost: CostSummary;
}

/** Aggregates for one (kind, profileId, model) entry; a profile has one engine type. */
export interface ProfileUsage {
  kind: string;
  profileId: string;
  model: string;
  calls: number;
  failedCalls: number;
  cancelledCalls: number;
  tokens: TokenStats;
  tokensKnown: boolean;
  decodeTokensPerSecond?: number;
  avgTtftMs?: number;
  timeMs: number;
  audioInMs: number;
  charsIn: number;
  audioOutMs: number;
  cost: CostSummary;
}

/** One metered kind of a dialogue message (tool excluded). */
export interface MessageKindUsage {
  kind: "llm" | "stt" | "tts" | "decision";
  profileId: string;
  model: string;
  calls: number;
  failedCalls: number;
  cancelledCalls: number;
  tokens: TokenStats;
  tokensKnown: boolean;
  timeMs: number;
  audioInMs: number;
  charsIn: number;
  audioOutMs: number;
  avgTtftMs?: number | null;
  cost: CostSummary;
  decisions?: DecisionCall[];
}

/** Parsed decision-model provider response attached to one decision call. */
export interface DecisionDetail {
  questionKey: string;
  modelChoice?: string;
  confidence?: number | null;
  threshold?: number | null;
  probabilities?: Record<string, number>;
  refusal?: string;
  responseId?: string;
  model?: string;
  provider?: string;
  /** Decision actually applied after threshold and fallback handling. */
  effective: string;
  /** Fallback reason ("low_confidence", "refused", …); empty when none. */
  fallback?: string;
  /** Compact raw provider JSON response. */
  responseJson?: string;
}

export interface DecisionCall {
  recordId: string;
  occurredAt: string;
  outcome: string;
  durationMs: number;
  tokens: TokenStats;
  tokensKnown: boolean;
  costMicros?: number | null;
  detail?: DecisionDetail | null;
}

/** All-time global usage summary returned by GetUsageSummary. */
export interface UsageSummary {
  overall: OverallUsage;
  profiles: ProfileUsage[];
  /** Records not attributed to a message (tool records excluded). */
  unattributed: MessageKindUsage[];
}

/** One dialogue message with its metered usage groups and reply stats. */
export interface UsageMessage {
  messageId: string;
  role: string;
  status: string;
  createdAt: string;
  text: string;
  reply?: MessageStats;
  groups: MessageKindUsage[];
}

/** One keyset page of usage detail messages, chronological within the page. */
export interface UsageMessagesPage {
  messages: UsageMessage[];
  olderCursor: string;
  newerCursor: string;
}

export type JournalSource = "current" | "previous";

export type RecordingLevel = "debug" | "info" | "warn" | "error";

export interface JournalBounds {
  width: number;
  height: number;
  x: number;
  y: number;
}

/** Log file paths and live logging-level state for the Journal window. */
export interface JournalInfo {
  logPath: string;
  backupPath: string;
  fileSizeBytes: number;
  maxFileSizeBytes: number;
  backupAvailable: boolean;
  recordingLevel: RecordingLevel;
  levelEditable: boolean;
  /** Empty unless the level is locked; UI copy uses the fixed env message for any non-empty value. */
  levelLockedReason: "" | "env" | "dotenv";
  appliesLive: boolean;
  restartRequired: boolean;
}

export interface JournalTailRequest {
  source: JournalSource;
  maxLines: number;
  maxBytes: number;
}

/** Last complete lines of a log; `nextOffset` is the byte offset after them. */
export interface JournalTail {
  source: JournalSource;
  /** Opaque file identity token; changes when the file is replaced/rotated. */
  generation: string;
  fileSizeBytes: number;
  truncated: boolean;
  lines: string[];
  nextOffset: number;
}

export interface JournalSinceRequest {
  source: JournalSource;
  offsetBytes: number;
  generation: string;
  maxBytes: number;
}

export interface JournalBatch {
  generation: string;
  fileSizeBytes: number;
  lines: string[];
  nextOffset: number;
  rotated: boolean;
}

export interface RecordingLevelResult {
  recordingLevel: RecordingLevel;
  persisted: boolean;
  appliedLive: boolean;
}

export interface Backend {
  /** Starts generation; returns the assistant reply ID, events arrive via onReplyEvent. */
  sendMessage(text: string): Promise<string>;
  /** Returns one keyset page of the single dialogue; empty cursor returns the newest page. */
  getHistory(cursor: string, direction: PageDirection, limit: number): Promise<HistoryPage>;
  /** Cancels the active reply by stable reply ID; stale or finished IDs are safe no-ops. */
  cancelReply(replyID: string): Promise<void>;
  getSettings(): Promise<Settings>;
  updateDefaultModel(args: UpdateDefaultModelArgs): Promise<void>;
  selectSTTProfile(id: string): Promise<void>;
  selectTTSProfile(id: string): Promise<void>;
  /** Empty string disables arbitration (immediate yield). */
  selectArbiterProfile(id: string): Promise<void>;
  /** Empty string restores the built-in arbiter system prompt. */
  updateArbiterSystemPrompt(prompt: string): Promise<void>;
  /** Empty string restores the built-in retort prompt. */
  updateArbiterRetortPrompt(prompt: string): Promise<void>;
  updatePlaybackVolume(volume: number): Promise<void>;
  updateTTSVoice(voice: string): Promise<void>;
  updateBargeIn(enabled: boolean): Promise<void>;
  updateNoiseSuppression(enabled: boolean): Promise<void>;
  updateNoiseSuppressionDb(db: number): Promise<void>;
  updateMicSensitivityDb(db: number): Promise<void>;
  updateFragmentSilenceMs(ms: number): Promise<void>;
  updateSendSilenceMs(ms: number): Promise<void>;
  updateTTSPhraseLimitRunes(runes: number): Promise<void>;
  updatePreserveThinking(enabled: boolean): Promise<void>;
  updateMicrophoneEnabled(enabled: boolean): Promise<void>;
  updateLilyVoiceEnabled(enabled: boolean): Promise<void>;
  /** Empty string selects the system default input device. */
  selectAudioInputDevice(id: string): Promise<void>;
  /** Empty string selects the system default output device. */
  selectAudioOutputDevice(id: string): Promise<void>;
  getProfiles(): Promise<ProfilesSnapshot>;
  createProfile(input: ProfileInput): Promise<EngineProfile>;
  updateProfile(input: ProfileInput): Promise<EngineProfile>;
  deleteProfile(kind: string, id: string): Promise<void>;
  setSecret(ref: string, value: string): Promise<SecretStatus>;
  clearSecret(ref: string): Promise<SecretStatus>;
  /** Returns the committed global tool switch value; fails closed before load. */
  getToolsEnabled(): Promise<boolean>;
  /** Sets the global tool switch; resolves to the committed value. */
  setToolsEnabled(enabled: boolean): Promise<boolean>;
  getMCPServers(): Promise<MCPSnapshot>;
  /** Reloads only the MCP section; config load problems arrive as snapshot.reloadError. */
  reloadMCP(): Promise<MCPSnapshot>;
  confirmMCPTrust(id: string, fingerprint: string): Promise<MCPSnapshot>;
  reconnectMCP(id: string): Promise<MCPSnapshot>;
  setMCPServerEnabled(id: string, enabled: boolean): Promise<MCPSnapshot>;
  setMCPToolEnabled(toolID: string, enabled: boolean): Promise<MCPSnapshot>;
  getInstructions(): Promise<SystemInstruction[]>;
  createInstruction(
    name: string,
    content: string,
    enabled: boolean,
  ): Promise<SystemInstruction[]>;
  updateInstruction(
    id: string,
    name: string,
    content: string,
    enabled: boolean,
  ): Promise<SystemInstruction[]>;
  deleteInstruction(id: string): Promise<SystemInstruction[]>;
  reorderInstructions(ids: string[]): Promise<SystemInstruction[]>;
  /**
   * Applies an ordered target-free microphone intent. Returns true only when
   * applied; false (without error) when stale/superseded. Real failures reject.
   */
  setMicIntent(sequence: number, enabled: boolean): Promise<boolean>;
  getVoiceStatus(): Promise<VoiceStatus>;
  /** Authoritative continuous dictation draft snapshot. */
  getVoiceDraft(): Promise<VoiceDraft>;
  /** Clears a recoverable draft (or no-op when idle); rejects while a draft is active. */
  dismissVoiceDraft(): Promise<void>;
  /** Live playback volume [0, 1] (applied immediately). */
  setVoiceVolume(volume: number): Promise<void>;
  /** Stops speech playback for the given assistant message without cancelling generation or the mic. */
  stopPlayback(messageId: string): Promise<void>;
  /** Lists audio devices; available=false when audio is unavailable in this build. */
  getAudioDevices(): Promise<AudioDevices>;
  /** Starts tapping the given input device (empty string = system default) for mic level events. */
  startMicMonitor(deviceId: string): Promise<void>;
  stopMicMonitor(): Promise<void>;
  /** Global all-time usage summary (Overall, profiles and unattributed detail). */
  getUsageSummary(): Promise<UsageSummary>;
  /** Paginated per-message usage detail for the single dialogue. */
  getUsageMessages(
    cursor: string,
    direction: PageDirection,
    limit: number,
  ): Promise<UsageMessagesPage>;
  /** Opens the separate Journal (log viewer) window, optionally at the given bounds. */
  openJournal(bounds?: JournalBounds): Promise<void>;
  getJournalInfo(): Promise<JournalInfo>;
  readJournalTail(req: JournalTailRequest): Promise<JournalTail>;
  readJournalSince(req: JournalSinceRequest): Promise<JournalBatch>;
  setRecordingLevel(level: RecordingLevel): Promise<RecordingLevelResult>;
  openJournalLocation(source: JournalSource): Promise<void>;
  /** Subscribes to stream events; returns an unsubscribe function. */
  onReplyEvent(handler: (event: ReplyEventDTO) => void): () => void;
  onVoiceState(handler: (event: VoiceStateEvent) => void): () => void;
  onVoiceDraft(handler: (event: VoiceDraft) => void): () => void;
  onVoiceTranscript(handler: (event: VoiceTranscriptEvent) => void): () => void;
  onVoiceInterruption(handler: (event: VoiceInterruptionEvent) => void): () => void;
  onVoiceMicLevel(handler: (event: VoiceMicLevelEvent) => void): () => void;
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

/** Mock-only startup failure trigger for the browser startup error screen. */
function mockStartupFailure(): Error | null {
  if (typeof window === "undefined") {
    return null;
  }
  try {
    const raw = window.localStorage.getItem("lily.startup.mockInitError");
    if (!raw || raw === "0") {
      return null;
    }
    if (raw === "long") {
      return new Error(`mock startup failed: ${"x".repeat(3000)}`);
    }
    if (raw === "1") {
      return new Error("mock backend init failed (lily.startup.mockInitError)");
    }
    return new Error(raw);
  } catch {
    return null;
  }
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
    const startupFailure = mockStartupFailure();
    if (startupFailure !== null) {
      throw startupFailure;
    }
    const { mockBackend } = await import("./mockBackend");
    return mockBackend;
  }
  throw new Error(
    "Wails bindings are not generated: run `wails3 generate bindings` (or set VITE_BACKEND=mock)",
  );
}
