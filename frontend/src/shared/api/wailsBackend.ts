// Backend implementation over generated Wails bindings + runtime events.
//
// Bindings (`wails3 generate bindings`) live in frontend/bindings/:
//   - github.com/lynvael/Lily/internal/ui/chatservice.js
//   - github.com/lynvael/Lily/internal/ui/settingsservice.js
//   - github.com/lynvael/Lily/internal/ui/profilesservice.js
//   - github.com/lynvael/Lily/internal/ui/voiceservice.js (optional, voice build)
//   - github.com/lynvael/Lily/internal/ui/models.js (JSDoc DTO types)
//   - events/index.js (event names)
//
// These are JS modules (not TS), so types are declared here and mirror models.js.
// import.meta.glob does not fail when bindings are not generated yet (it returns
// an empty object), so the file compiles before generation; afterwards modules
// are picked up automatically without editing this file.

import { Events } from "@wailsio/runtime";
import type {
  AudioDevice,
  AudioDevices,
  Backend,
  ContextOccupancy,
  CostBreakdown,
  CostSummary,
  DecisionCall,
  DecisionDetail,
  EngineCapabilities,
  EngineDescriptor,
  EngineProfile,
  HistoryPage,
  InterruptionDecision,
  JournalBatch,
  JournalInfo,
  JournalSinceRequest,
  JournalSource,
  JournalTail,
  JournalTailRequest,
  MCPServer,
  MCPServerDescription,
  MCPSnapshot,
  MCPTool,
  Message,
  MessageActivity,
  MessageActivityEntry,
  MessageActivityMetadata,
  MessageActivityRange,
  MessageActivityRound,
  MessageActivityTiming,
  MessageKindUsage,
  MessageStats,
  MessageToolCall,
  ModelRef,
  OverallUsage,
  PageDirection,
  ParamSpec,
  ProfileInput,
  ProfileUsage,
  ProfilesSnapshot,
  RecordingLevel,
  RecordingLevelResult,
  ReplyStepStats,
  SecretStatus,
  Settings,
  SystemInstruction,
  TokenStats,
  ToolCallStats,
  ToolCallStatus,
  UpdateDefaultModelArgs,
  UsageMessage,
  UsageMessagesPage,
  UsageSummary,
  VoiceDraft,
  VoiceDraftStatus,
  VoiceInterruptionEvent,
  VoiceMicLevelEvent,
  VoiceState,
  VoiceStateEvent,
  VoiceStatus,
  VoiceTranscriptEvent,
} from "./backend";
import {
  DEFAULT_BARGE_IN,
  DEFAULT_FRAGMENT_SILENCE_MS,
  DEFAULT_LILY_VOICE_ENABLED,
  DEFAULT_MIC_SENSITIVITY_DB,
  DEFAULT_MICROPHONE_ENABLED,
  DEFAULT_NOISE_SUPPRESSION,
  DEFAULT_NOISE_SUPPRESSION_DB,
  DEFAULT_PRESERVE_THINKING,
  DEFAULT_SEND_SILENCE_MS,
  DEFAULT_TTS_PHRASE_LIMIT_RUNES,
} from "./defaults";

interface ChatServiceModule {
  SendMessage(text: string): Promise<string>;
  GetHistory(cursor: string, direction: string, limit: number): Promise<unknown>;
  CancelReply(replyID: string): Promise<void>;
}

interface SettingsServiceModule {
  GetSettings(): Promise<Settings>;
  UpdateDefaultModel(args: UpdateDefaultModelArgs): Promise<void>;
  SelectSTTProfile(id: string): Promise<void>;
  SelectTTSProfile(id: string): Promise<void>;
  SelectArbiterProfile(id: string): Promise<void>;
  UpdateArbiterSystemPrompt(prompt: string): Promise<void>;
  UpdateArbiterRetortPrompt(prompt: string): Promise<void>;
  UpdatePlaybackVolume(volume: number): Promise<void>;
  UpdateTTSVoice(voice: string): Promise<void>;
  UpdateBargeIn(enabled: boolean): Promise<void>;
  UpdateNoiseSuppression(enabled: boolean): Promise<void>;
  UpdateNoiseSuppressionDb(db: number): Promise<void>;
  UpdateMicSensitivityDb(db: number): Promise<void>;
  UpdateFragmentSilenceMs(ms: number): Promise<void>;
  UpdateSendSilenceMs(ms: number): Promise<void>;
  UpdateTTSPhraseLimitRunes(runes: number): Promise<void>;
  UpdatePreserveThinking(enabled: boolean): Promise<void>;
  UpdateMicrophoneEnabled(enabled: boolean): Promise<void>;
  UpdateLilyVoiceEnabled(enabled: boolean): Promise<void>;
  SelectAudioInputDevice(id: string): Promise<void>;
  SelectAudioOutputDevice(id: string): Promise<void>;
}

interface ProfilesServiceModule {
  GetProfiles(): Promise<ProfilesSnapshot>;
  CreateProfile(args: ProfileInput): Promise<EngineProfile>;
  UpdateProfile(args: ProfileInput): Promise<EngineProfile>;
  DeleteProfile(kind: string, id: string): Promise<void>;
  SetSecret(ref: string, value: string): Promise<SecretStatus>;
  ClearSecret(ref: string): Promise<SecretStatus>;
}

interface VoiceServiceModule {
  SetMicIntent(sequence: number, enabled: boolean): Promise<boolean>;
  GetVoiceStatus(): Promise<VoiceStatus>;
  GetVoiceDraft(): Promise<VoiceDraft>;
  DismissVoiceDraft(): Promise<void>;
  SetVolume(volume: number): Promise<void>;
  StopPlayback(messageID: string): Promise<void>;
  GetAudioDevices(): Promise<AudioDevices>;
  StartMicMonitor(deviceID: string): Promise<void>;
  StopMicMonitor(): Promise<void>;
}

interface UsageServiceModule {
  GetUsageSummary(): Promise<unknown>;
  GetUsageMessages(cursor: string, direction: string, limit: number): Promise<unknown>;
}

interface JournalServiceModule {
  OpenJournal(bounds?: unknown): Promise<void>;
  GetJournalInfo(): Promise<unknown>;
  ReadJournalTail(req: JournalTailRequest): Promise<unknown>;
  ReadJournalSince(req: JournalSinceRequest): Promise<unknown>;
  SetRecordingLevel(level: string): Promise<unknown>;
  OpenJournalLocation(source: string): Promise<void>;
}

interface MCPServiceModule {
  GetMCPServers(): Promise<unknown>;
  ReloadMCP(): Promise<unknown>;
  ConfirmMCPTrust(id: string, fingerprint: string): Promise<unknown>;
  ReconnectMCP(id: string): Promise<unknown>;
  SetMCPServerEnabled(id: string, enabled: boolean): Promise<unknown>;
  SetMCPToolEnabled(toolID: string, enabled: boolean): Promise<unknown>;
}

interface ToolsServiceModule {
  GetToolsEnabled(): Promise<unknown>;
  SetToolsEnabled(enabled: boolean): Promise<unknown>;
}

interface InstructionsServiceModule {
  GetInstructions(): Promise<unknown>;
  CreateInstruction(name: string, content: string, enabled: boolean): Promise<unknown>;
  UpdateInstruction(
    id: string,
    name: string,
    content: string,
    enabled: boolean,
  ): Promise<unknown>;
  DeleteInstruction(id: string): Promise<unknown>;
  ReorderInstructions(ids: string[]): Promise<unknown>;
}

const chatServiceModules = import.meta.glob<ChatServiceModule>(
  "../../../bindings/**/chatservice.js",
);
const settingsServiceModules = import.meta.glob<SettingsServiceModule>(
  "../../../bindings/**/settingsservice.js",
);
const profilesServiceModules = import.meta.glob<ProfilesServiceModule>(
  "../../../bindings/**/profilesservice.js",
);
const voiceServiceModules = import.meta.glob<VoiceServiceModule>(
  "../../../bindings/**/voiceservice.js",
);
// Optional: the statistics service may be absent from bindings generated
// before the dialogue-statistics feature.
const usageServiceModules = import.meta.glob<UsageServiceModule>(
  "../../../bindings/**/usageservice.js",
);
// Optional: the journal service is present only after its bindings are generated.
const journalServiceModules = import.meta.glob<JournalServiceModule>(
  "../../../bindings/**/journalservice.js",
);
const mcpServiceModules = import.meta.glob<MCPServiceModule>(
  "../../../bindings/**/mcpservice.js",
);
const toolsServiceModules = import.meta.glob<ToolsServiceModule>(
  "../../../bindings/**/toolsservice.js",
);
const instructionsServiceModules = import.meta.glob<InstructionsServiceModule>(
  "../../../bindings/**/instructionsservice.js",
);

export function wailsBindingsAvailable(): boolean {
  return (
    Object.keys(chatServiceModules).length > 0 &&
    Object.keys(settingsServiceModules).length > 0 &&
    Object.keys(profilesServiceModules).length > 0
  );
}

function voiceBindingsAvailable(): boolean {
  return Object.keys(voiceServiceModules).length > 0;
}

let chatServicePromise: Promise<ChatServiceModule> | null = null;
let settingsServicePromise: Promise<SettingsServiceModule> | null = null;
let profilesServicePromise: Promise<ProfilesServiceModule> | null = null;
let voiceServicePromise: Promise<VoiceServiceModule> | null = null;
let usageServicePromise: Promise<UsageServiceModule> | null = null;
let journalServicePromise: Promise<JournalServiceModule> | null = null;
let mcpServicePromise: Promise<MCPServiceModule> | null = null;
let toolsServicePromise: Promise<ToolsServiceModule> | null = null;
let instructionsServicePromise: Promise<InstructionsServiceModule> | null = null;

// Loader from import.meta.glob — already a dynamic import of the generated module.
function firstLoader<T>(modules: Record<string, () => Promise<T>>, name: string): () => Promise<T> {
  const loader = Object.values(modules)[0];
  if (!loader) {
    throw new Error(`bindings for ${name} not found in frontend/bindings`);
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

function loadProfilesService(): Promise<ProfilesServiceModule> {
  if (Object.keys(profilesServiceModules).length === 0) {
    return Promise.reject(
      new Error(
        "ProfilesService bindings not found in frontend/bindings: run `wails3 generate bindings`",
      ),
    );
  }
  profilesServicePromise ??= firstLoader(profilesServiceModules, "ProfilesService")();
  return profilesServicePromise;
}

async function profilesCall<T>(
  method: keyof ProfilesServiceModule,
  ...args: unknown[]
): Promise<T> {
  const service = await loadProfilesService();
  const fn = (service as unknown as Record<string, unknown>)[method as string];
  if (typeof fn !== "function") {
    throw new Error(
      `ProfilesService.${String(method)} is missing from generated bindings: run \`wails3 generate bindings\``,
    );
  }
  return await (fn as (...callArgs: unknown[]) => Promise<T>)(...args);
}

function loadVoiceService(): Promise<VoiceServiceModule> {
  voiceServicePromise ??= firstLoader(voiceServiceModules, "VoiceService")();
  return voiceServicePromise;
}

function usageBindingsAvailable(): boolean {
  return Object.keys(usageServiceModules).length > 0;
}

const MISSING_USAGE_BINDINGS =
  "UsageService bindings not found in frontend/bindings: run `wails3 generate bindings`";

function loadUsageService(): Promise<UsageServiceModule> {
  if (!usageBindingsAvailable()) {
    return Promise.reject(new Error(MISSING_USAGE_BINDINGS));
  }
  usageServicePromise ??= firstLoader(usageServiceModules, "UsageService")();
  return usageServicePromise;
}

const MISSING_JOURNAL_BINDINGS =
  "JournalService bindings not found in frontend/bindings: run `wails3 generate bindings`";

function journalBindingsAvailable(): boolean {
  return Object.keys(journalServiceModules).length > 0;
}

function loadJournalService(): Promise<JournalServiceModule> {
  if (!journalBindingsAvailable()) {
    return Promise.reject(new Error(MISSING_JOURNAL_BINDINGS));
  }
  journalServicePromise ??= firstLoader(journalServiceModules, "JournalService")();
  return journalServicePromise;
}

async function journalCall<T>(method: keyof JournalServiceModule, ...args: unknown[]): Promise<T> {
  const service = await loadJournalService();
  const fn = (service as unknown as Record<string, unknown>)[method as string];
  if (typeof fn !== "function") {
    throw new Error(
      `JournalService.${String(method)} is missing from generated bindings: run \`wails3 generate bindings\``,
    );
  }
  return await (fn as (...callArgs: unknown[]) => Promise<T>).call(service, ...args);
}

const MISSING_MCP_BINDINGS =
  "MCPService bindings not found in frontend/bindings: run `wails3 generate bindings`";
const MISSING_TOOLS_BINDINGS =
  "ToolsService bindings not found in frontend/bindings: run `wails3 generate bindings`";
const MISSING_INSTRUCTIONS_BINDINGS =
  "InstructionsService bindings not found in frontend/bindings: run `wails3 generate bindings`";

function loadMCPService(): Promise<MCPServiceModule> {
  if (Object.keys(mcpServiceModules).length === 0) {
    return Promise.reject(new Error(MISSING_MCP_BINDINGS));
  }
  mcpServicePromise ??= firstLoader(mcpServiceModules, "MCPService")();
  return mcpServicePromise;
}

function loadToolsService(): Promise<ToolsServiceModule> {
  if (Object.keys(toolsServiceModules).length === 0) {
    return Promise.reject(new Error(MISSING_TOOLS_BINDINGS));
  }
  toolsServicePromise ??= firstLoader(toolsServiceModules, "ToolsService")();
  return toolsServicePromise;
}

function loadInstructionsService(): Promise<InstructionsServiceModule> {
  if (Object.keys(instructionsServiceModules).length === 0) {
    return Promise.reject(new Error(MISSING_INSTRUCTIONS_BINDINGS));
  }
  instructionsServicePromise ??= firstLoader(instructionsServiceModules, "InstructionsService")();
  return instructionsServicePromise;
}

async function mcpCall<T>(method: keyof MCPServiceModule, ...args: unknown[]): Promise<T> {
  const service = await loadMCPService();
  const fn = (service as unknown as Record<string, unknown>)[method as string];
  if (typeof fn !== "function") {
    throw new Error(
      `MCPService.${String(method)} is missing from generated bindings: run \`wails3 generate bindings\``,
    );
  }
  return await (fn as (...callArgs: unknown[]) => Promise<T>).call(service, ...args);
}

async function toolsCall<T>(method: keyof ToolsServiceModule, ...args: unknown[]): Promise<T> {
  const service = await loadToolsService();
  const fn = (service as unknown as Record<string, unknown>)[method as string];
  if (typeof fn !== "function") {
    throw new Error(
      `ToolsService.${String(method)} is missing from generated bindings: run \`wails3 generate bindings\``,
    );
  }
  return await (fn as (...callArgs: unknown[]) => Promise<T>).call(service, ...args);
}

async function instructionsCall<T>(
  method: keyof InstructionsServiceModule,
  ...args: unknown[]
): Promise<T> {
  const service = await loadInstructionsService();
  const fn = (service as unknown as Record<string, unknown>)[method as string];
  if (typeof fn !== "function") {
    throw new Error(
      `InstructionsService.${String(method)} is missing from generated bindings: run \`wails3 generate bindings\``,
    );
  }
  return await (fn as (...callArgs: unknown[]) => Promise<T>).call(service, ...args);
}

function normalizeJournalSource(value: unknown, fallback: JournalSource = "current"): JournalSource {
  return value === "previous" || value === "current" ? value : fallback;
}

function normalizeRecordingLevel(value: unknown, fallback: RecordingLevel = "info"): RecordingLevel {
  return value === "debug" || value === "info" || value === "warn" || value === "error"
    ? value
    : fallback;
}

function nonNegativeNumberOr(value: unknown, fallback: number): number {
  return typeof value === "number" && Number.isFinite(value) && value >= 0 ? value : fallback;
}

function stringArrayOf(value: unknown): string[] {
  return Array.isArray(value)
    ? value.filter((item): item is string => typeof item === "string")
    : [];
}

function normalizeJournalInfo(raw: unknown): JournalInfo {
  const object = isRecord(raw) ? raw : {};
  const levelLockedReason =
    object.levelLockedReason === "env" || object.levelLockedReason === "dotenv"
      ? object.levelLockedReason
      : "";
  return {
    logPath: stringOr(object.logPath),
    backupPath: stringOr(object.backupPath),
    fileSizeBytes: nonNegativeNumberOr(object.fileSizeBytes, 0),
    maxFileSizeBytes: nonNegativeNumberOr(object.maxFileSizeBytes, 0),
    backupAvailable: booleanOr(object.backupAvailable, false),
    recordingLevel: normalizeRecordingLevel(object.recordingLevel, "info"),
    levelEditable: booleanOr(object.levelEditable, levelLockedReason === ""),
    levelLockedReason,
    appliesLive: booleanOr(object.appliesLive, true),
    restartRequired: booleanOr(object.restartRequired, false),
  };
}

function normalizeJournalTail(raw: unknown, fallbackSource: JournalSource): JournalTail {
  const object = isRecord(raw) ? raw : {};
  const fileSizeBytes = nonNegativeNumberOr(object.fileSizeBytes, 0);
  return {
    source: normalizeJournalSource(object.source, fallbackSource),
    generation: stringOr(object.generation),
    fileSizeBytes,
    truncated: booleanOr(object.truncated, false),
    lines: stringArrayOf(object.lines),
    nextOffset: nonNegativeNumberOr(object.nextOffset, fileSizeBytes),
  };
}

function normalizeJournalBatch(raw: unknown): JournalBatch {
  const object = isRecord(raw) ? raw : {};
  return {
    generation: stringOr(object.generation),
    fileSizeBytes: nonNegativeNumberOr(object.fileSizeBytes, 0),
    lines: stringArrayOf(object.lines),
    nextOffset: nonNegativeNumberOr(object.nextOffset, 0),
    rotated: booleanOr(object.rotated, false),
  };
}

function normalizeRecordingLevelResult(raw: unknown, requested: RecordingLevel): RecordingLevelResult {
  const object = isRecord(raw) ? raw : {};
  return {
    recordingLevel: normalizeRecordingLevel(object.recordingLevel, requested),
    persisted: booleanOr(object.persisted, true),
    appliedLive: booleanOr(object.appliedLive, true),
  };
}

function idleVoiceDraft(version = 0): VoiceDraft {
  return {
    version,
    status: "idle",
    text: "",
    countdownMs: 0,
    autoSend: false,
    recoverable: false,
    pendingFragments: 0,
  };
}

function normalizeDraftStatus(value: unknown): VoiceDraftStatus {
  return value === "capturing" || value === "transcribing" || value === "recoverable"
    ? value
    : "idle";
}

function normalizeVoiceDraft(raw: unknown): VoiceDraft {
  if (!isRecord(raw)) {
    return idleVoiceDraft();
  }
  const version =
    typeof raw.version === "number" && Number.isSafeInteger(raw.version) && raw.version >= 0
      ? raw.version
      : 0;
  const status = normalizeDraftStatus(raw.status);
  if (status === "idle") {
    return idleVoiceDraft(version);
  }
  const countdownMs =
    typeof raw.countdownMs === "number" && Number.isFinite(raw.countdownMs)
      ? Math.max(0, raw.countdownMs)
      : 0;
  const pendingFragments =
    typeof raw.pendingFragments === "number" &&
    Number.isSafeInteger(raw.pendingFragments) &&
    raw.pendingFragments >= 0
      ? raw.pendingFragments
      : 0;
  return {
    version,
    status,
    text: typeof raw.text === "string" ? raw.text : "",
    countdownMs,
    autoSend: raw.autoSend === true,
    recoverable: raw.recoverable === true,
    pendingFragments,
    ...(typeof raw.error === "string" && raw.error !== "" ? { error: raw.error } : {}),
  };
}

const UNAVAILABLE_VOICE_STATUS: VoiceStatus = {
  state: "idle",
  available: false,
  micEnabled: false,
  playbackMessageId: "",
  volume: 1,
  draft: idleVoiceDraft(),
};

const UNAVAILABLE_AUDIO_DEVICES: AudioDevices = { available: false, inputs: [], outputs: [] };

function normalizeAudioDevice(raw: Partial<AudioDevice> | null | undefined): AudioDevice {
  return {
    id: raw?.id ?? "",
    name: raw?.name ?? "",
    isDefault: raw?.isDefault ?? false,
  };
}

async function voiceCall(method: keyof VoiceServiceModule, ...args: unknown[]): Promise<void> {
  const service = await loadVoiceService();
  const fn = (service as unknown as Record<string, unknown>)[method as string];
  if (typeof fn !== "function") {
    throw new Error(
      `VoiceService.${String(method)} is missing from generated bindings: run \`wails3 generate bindings\``,
    );
  }
  await (fn as (...callArgs: unknown[]) => Promise<void>)(...args);
}

// New SettingsService methods may be absent in stale bindings generated before
// the voice increment; fail with a clear hint instead of a TypeError.
async function settingsCall(method: keyof SettingsServiceModule, ...args: unknown[]): Promise<void> {
  const service = await loadSettingsService();
  const fn = (service as unknown as Record<string, unknown>)[method as string];
  if (typeof fn !== "function") {
    throw new Error(
      `SettingsService.${String(method)} is missing from generated bindings: run \`wails3 generate bindings\``,
    );
  }
  await (fn as (...callArgs: unknown[]) => Promise<void>)(...args);
}

// Go nil slices marshal as null; everything else is guaranteed by the DTO.
// Fields added after older generated bindings may be absent; fill defaults.
function normalizeSettings(raw: Settings): Settings {
  const partial = raw as Partial<Settings>;
  return {
    ...raw,
    defaultModel: {
      ...raw.defaultModel,
      params: {
        ...raw.defaultModel.params,
        stop: raw.defaultModel.params.stop ?? [],
      },
    },
    bargeIn: typeof partial.bargeIn === "boolean" ? partial.bargeIn : DEFAULT_BARGE_IN,
    noiseSuppression: partial.noiseSuppression ?? DEFAULT_NOISE_SUPPRESSION,
    noiseSuppressionDb:
      typeof partial.noiseSuppressionDb === "number"
        ? partial.noiseSuppressionDb
        : DEFAULT_NOISE_SUPPRESSION_DB,
    micSensitivityDb:
      typeof partial.micSensitivityDb === "number" &&
      Number.isFinite(partial.micSensitivityDb)
        ? partial.micSensitivityDb
        : DEFAULT_MIC_SENSITIVITY_DB,
    fragmentSilenceMs:
      typeof partial.fragmentSilenceMs === "number" &&
      Number.isFinite(partial.fragmentSilenceMs)
        ? partial.fragmentSilenceMs
        : DEFAULT_FRAGMENT_SILENCE_MS,
    sendSilenceMs:
      typeof partial.sendSilenceMs === "number" && Number.isFinite(partial.sendSilenceMs)
        ? partial.sendSilenceMs
        : DEFAULT_SEND_SILENCE_MS,
    ttsPhraseLimitRunes:
      typeof partial.ttsPhraseLimitRunes === "number"
        ? partial.ttsPhraseLimitRunes
        : DEFAULT_TTS_PHRASE_LIMIT_RUNES,
    preserveThinking:
      typeof partial.preserveThinking === "boolean"
        ? partial.preserveThinking
        : DEFAULT_PRESERVE_THINKING,
    microphoneEnabled:
      typeof partial.microphoneEnabled === "boolean"
        ? partial.microphoneEnabled
        : DEFAULT_MICROPHONE_ENABLED,
    lilyVoiceEnabled:
      typeof partial.lilyVoiceEnabled === "boolean"
        ? partial.lilyVoiceEnabled
        : DEFAULT_LILY_VOICE_ENABLED,
    audioInputDevice: partial.audioInputDevice ?? "",
    audioOutputDevice: partial.audioOutputDevice ?? "",
  };
}

// Schema fields (default/enum/min/max/step) are optional in the DTO; the rest
// is filled by the generated binding constructors.
function normalizeParamSpec(raw: ParamSpec): ParamSpec {
  return {
    key: raw.key,
    label: raw.label,
    help: raw.help,
    kind: raw.kind,
    required: raw.required,
    ...(raw.default !== undefined ? { default: raw.default } : {}),
    ...(Array.isArray(raw.enum) && raw.enum.length > 0
      ? { enum: raw.enum.map((option) => ({ value: option.value, label: option.label })) }
      : {}),
    ...(typeof raw.min === "number" ? { min: raw.min } : {}),
    ...(typeof raw.max === "number" ? { max: raw.max } : {}),
    ...(typeof raw.step === "number" ? { step: raw.step } : {}),
  };
}

// Capabilities may be absent when the bindings predate the field.
function normalizeCapabilities(raw: Partial<EngineCapabilities> | undefined): EngineCapabilities {
  return {
    streaming: raw?.streaming ?? false,
    languages: Array.isArray(raw?.languages) ? raw.languages : [],
    voices: Array.isArray(raw?.voices) ? raw.voices : [],
    sampleRates: Array.isArray(raw?.sampleRates) ? raw.sampleRates : [],
    formats: Array.isArray(raw?.formats) ? raw.formats : [],
    soundTags: Array.isArray(raw?.soundTags) ? raw.soundTags : [],
    maxContextTokens: typeof raw?.maxContextTokens === "number" ? raw.maxContextTokens : 0,
  };
}

function normalizeEngine(raw: EngineDescriptor): EngineDescriptor {
  return {
    id: raw.id,
    type: raw.type,
    displayName: raw.displayName,
    description: raw.description,
    capabilities: normalizeCapabilities(raw.capabilities),
    params: raw.params.map(normalizeParamSpec),
  };
}

// Profile fields may be absent from older bindings; fill the DTO defaults.
function normalizeProfile(raw: EngineProfile): EngineProfile {
  return {
    id: raw.id ?? "",
    type: raw.type ?? "",
    engine: raw.engine ?? "",
    endpoint: raw.endpoint ?? "",
    model: raw.model ?? "",
    secretRef: raw.secretRef ?? "",
    hasSecret: raw.hasSecret ?? false,
    secretSource: raw.secretSource ?? "none",
    keyringStored: raw.keyringStored ?? false,
    keyringAvailable: raw.keyringAvailable ?? false,
    params: raw.params ?? {},
  };
}

function normalizeSecretStatus(raw: SecretStatus): SecretStatus {
  return {
    ref: raw.ref ?? "",
    hasSecret: raw.hasSecret ?? false,
    source: raw.source ?? "none",
    keyringStored: raw.keyringStored ?? false,
    keyringAvailable: raw.keyringAvailable ?? false,
  };
}

function normalizeProfilesSnapshot(raw: ProfilesSnapshot): ProfilesSnapshot {
  const profiles = (raw.profiles ?? []).map(normalizeProfile);
  const secretProfiles = profiles.filter((profile) => profile.secretRef.trim() !== "");
  const keyringAvailable =
    typeof raw.keyringAvailable === "boolean"
      ? raw.keyringAvailable
      : secretProfiles.length > 0 &&
        secretProfiles.every((profile) => profile.keyringAvailable);
  return {
    profiles,
    engines: (raw.engines ?? []).map(normalizeEngine),
    keyringAvailable,
  };
}

function normalizeMCPTool(raw: unknown): MCPTool {
  const object = isRecord(raw) ? raw : {};
  const tool: MCPTool = {
    id: stringOr(object.id),
    name: stringOr(object.name),
    enabled: booleanOr(object.enabled, true),
    available: booleanOr(object.available, false),
  };
  const title = stringOr(object.title);
  if (title !== "") {
    tool.title = title;
  }
  const description = stringOr(object.description);
  if (description !== "") {
    tool.description = description;
  }
  return tool;
}

function normalizeMCPDescription(raw: unknown): MCPServerDescription {
  const object = isRecord(raw) ? raw : {};
  return {
    command: stringOr(object.command),
    args: stringArrayOf(object.args),
    envKeys: stringArrayOf(object.envKeys),
    url: stringOr(object.url),
    headerKeys: stringArrayOf(object.headerKeys),
  };
}

function normalizeMCPServer(raw: unknown): MCPServer {
  const object = isRecord(raw) ? raw : {};
  const server: MCPServer = {
    id: stringOr(object.id),
    type: stringOr(object.type),
    status: stringOr(object.status),
    enabled: booleanOr(object.enabled, true),
    trusted: booleanOr(object.trusted, false),
    active: booleanOr(object.active, false),
    description: normalizeMCPDescription(object.description),
    tools: Array.isArray(object.tools) ? object.tools.map(normalizeMCPTool) : [],
  };
  const fingerprint = stringOr(object.fingerprint);
  if (fingerprint !== "") {
    server.fingerprint = fingerprint;
  }
  const error = stringOr(object.error);
  if (error !== "") {
    server.error = error;
  }
  const configError = stringOr(object.configError);
  if (configError !== "") {
    server.configError = configError;
  }
  return server;
}

function normalizeMCPSnapshot(raw: unknown): MCPSnapshot {
  const object = isRecord(raw) ? raw : {};
  const snapshot: MCPSnapshot = {
    servers: Array.isArray(object.servers)
      ? object.servers.map(normalizeMCPServer)
      : [],
  };
  const reloadError = stringOr(object.reloadError);
  if (reloadError !== "") {
    snapshot.reloadError = reloadError;
  }
  return snapshot;
}

function normalizeInstruction(raw: unknown): SystemInstruction {
  const object = isRecord(raw) ? raw : {};
  return {
    id: stringOr(object.id),
    name: stringOr(object.name),
    content: stringOr(object.content),
    enabled: booleanOr(object.enabled, false),
  };
}

function normalizeInstructions(raw: unknown): SystemInstruction[] {
  return Array.isArray(raw) ? raw.map(normalizeInstruction) : [];
}

// Event payloads (ReplyDeltaPayload etc. from models.js);
// field names are JSON tags from internal/ui/dto.go.
interface ReplyStartedPayload {
  messageId: string;
}
interface ReplyDeltaPayload {
  messageId: string;
  delta: string;
}
interface ReplyReasoningPayload {
  messageId: string;
  delta: string;
}
interface ReplyToolCallPayload {
  messageId: string;
  call: unknown;
}
interface ReplyActivityPayload {
  messageId: string;
  entries?: unknown;
  rounds?: unknown;
}
interface ReplyDonePayload {
  messageId: string;
  text: string;
  stats?: unknown;
}
interface ReplyFailedPayload {
  messageId: string;
  error: string;
  stats?: unknown;
}
interface ReplyCancelledPayload {
  messageId: string;
  stats?: unknown;
}
interface VoiceStatePayload {
  state: VoiceState;
  sessionId: string;
  micEnabled: boolean;
  playbackMessageId?: string;
  error?: string;
}
interface VoiceTranscriptPayload {
  text: string;
}
interface VoiceInterruptionPayload {
  sessionId: string;
  decision: InterruptionDecision;
  transcript: string;
}
interface VoiceMicLevelPayload {
  level: number;
  inputDbfs?: number;
  processed?: boolean;
  error?: string;
}

interface VoiceDraftPayload {
  version?: number;
  status?: string;
  text?: string;
  countdownMs?: number;
  autoSend?: boolean;
  recoverable?: boolean;
  pendingFragments?: number;
  error?: string;
}

// ---------------------------------------------------------------------------
// Dialogue statistics normalization mirroring internal/ui/dto.go. Missing or
// null values from older/missing bindings become zero/false defaults, and
// omitted pointer fields stay absent. Unknown state comes only from Go's
// *Known booleans and optional pointer fields, never from non-zero values.

type Loose = Record<string, unknown>;

function isRecord(value: unknown): value is Loose {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function numberOr(value: unknown, fallback: number): number {
  return typeof value === "number" && Number.isFinite(value) ? value : fallback;
}

function optionalNumber(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

function stringOr(value: unknown, fallback = ""): string {
  return typeof value === "string" ? value : fallback;
}

function booleanOr(value: unknown, fallback = false): boolean {
  return typeof value === "boolean" ? value : fallback;
}

function recordsOf(value: unknown): Loose[] {
  return Array.isArray(value) ? value.filter(isRecord) : [];
}

function normalizeTokenStats(raw: unknown): TokenStats {
  const object = isRecord(raw) ? raw : {};
  return {
    prompt: numberOr(object.prompt, 0),
    completion: numberOr(object.completion, 0),
    total: numberOr(object.total, 0),
    cachedPrompt: numberOr(object.cachedPrompt, 0),
    cacheWrite: numberOr(object.cacheWrite, 0),
    reasoning: numberOr(object.reasoning, 0),
  };
}

function normalizeCostBreakdown(raw: unknown): CostBreakdown | undefined {
  if (!isRecord(raw)) {
    return undefined;
  }
  const breakdown: CostBreakdown = {};
  const inputMicros = optionalNumber(raw.inputMicros);
  if (inputMicros !== undefined) {
    breakdown.inputMicros = inputMicros;
  }
  const cachedMicros = optionalNumber(raw.cachedMicros);
  if (cachedMicros !== undefined) {
    breakdown.cachedMicros = cachedMicros;
  }
  const cacheWriteMicros = optionalNumber(raw.cacheWriteMicros);
  if (cacheWriteMicros !== undefined) {
    breakdown.cacheWriteMicros = cacheWriteMicros;
  }
  const outputMicros = optionalNumber(raw.outputMicros);
  if (outputMicros !== undefined) {
    breakdown.outputMicros = outputMicros;
  }
  return breakdown;
}

function normalizeSteps(raw: unknown): ReplyStepStats[] {
  return recordsOf(raw).map((item) => {
    const step: ReplyStepStats = {
      kind: stringOr(item.kind, "model"),
      durationMs: numberOr(item.durationMs, 0),
    };
    if (typeof item.tool === "string" && item.tool !== "") {
      step.tool = item.tool;
    }
    if (typeof item.failed === "boolean") {
      step.failed = item.failed;
    }
    const ttftMs = optionalNumber(item.ttftMs);
    if (ttftMs !== undefined) {
      step.ttftMs = ttftMs;
    }
    if (isRecord(item.tokens)) {
      step.tokens = normalizeTokenStats(item.tokens);
    }
    return step;
  });
}

function normalizeToolCalls(raw: unknown): ToolCallStats[] {
  return recordsOf(raw).map((item) => ({
    name: stringOr(item.name),
    count: numberOr(item.count, 0),
    failed: numberOr(item.failed, 0),
    totalMs: numberOr(item.totalMs, 0),
  }));
}

function normalizeMessageStats(raw: unknown): MessageStats | null {
  if (!isRecord(raw)) {
    return null;
  }
  const stats: MessageStats = {
    model: stringOr(raw.model),
    profileId: stringOr(raw.profileId),
    modelMs: numberOr(raw.modelMs, 0),
    toolMs: numberOr(raw.toolMs, 0),
    decodeMs: numberOr(raw.decodeMs, 0),
    wallMs: numberOr(raw.wallMs, 0),
    contextWindow: numberOr(raw.contextWindow, 0),
    steps: normalizeSteps(raw.steps),
    toolCalls: normalizeToolCalls(raw.toolCalls),
  };
  if (isRecord(raw.tokens)) {
    stats.tokens = normalizeTokenStats(raw.tokens);
  }
  const costMicros = optionalNumber(raw.costMicros);
  if (costMicros !== undefined) {
    stats.costMicros = costMicros;
  }
  const costBreakdown = normalizeCostBreakdown(raw.costBreakdown);
  if (costBreakdown !== undefined) {
    stats.costBreakdown = costBreakdown;
  }
  const ttftMs = optionalNumber(raw.ttftMs);
  if (ttftMs !== undefined) {
    stats.ttftMs = ttftMs;
  }
  const decodeTokensPerSecond = optionalNumber(raw.decodeTokensPerSecond);
  if (decodeTokensPerSecond !== undefined) {
    stats.decodeTokensPerSecond = decodeTokensPerSecond;
  }
  const contextTokens = optionalNumber(raw.contextTokens);
  if (contextTokens !== undefined) {
    stats.contextTokens = contextTokens;
  }
  return stats;
}

function normalizeContext(raw: unknown): ContextOccupancy | null {
  if (!isRecord(raw)) {
    return null;
  }
  return {
    usedTokens: numberOr(raw.usedTokens, 0),
    windowTokens: numberOr(raw.windowTokens, 0),
  };
}

function normalizeToolCallStatus(value: unknown): ToolCallStatus {
  return value === "running" ||
    value === "completed" ||
    value === "failed" ||
    value === "cancelled"
    ? value
    : "failed";
}

function normalizeMessageToolCall(raw: unknown): MessageToolCall {
  const object = isRecord(raw) ? raw : {};
  const call: MessageToolCall = {
    id: stringOr(object.id),
    name: stringOr(object.name),
    arguments: stringOr(object.arguments),
    status: normalizeToolCallStatus(object.status),
    durationMs: numberOr(object.durationMs, 0),
  };
  const result = stringOr(object.result);
  if (result !== "") {
    call.result = result;
  }
  if (booleanOr(object.isError, false)) {
    call.isError = true;
  }
  if (booleanOr(object.truncated, false)) {
    call.truncated = true;
  }
  return call;
}

function normalizeMessageToolCalls(raw: unknown): MessageToolCall[] {
  return Array.isArray(raw) ? raw.map(normalizeMessageToolCall) : [];
}

function normalizeActivityRange(raw: unknown): MessageActivityRange | undefined {
  if (!isRecord(raw)) {
    return undefined;
  }
  const source = stringOr(raw.source);
  const start = raw.start;
  const end = raw.end;
  if (
    source === "" ||
    typeof start !== "number" ||
    !Number.isInteger(start) ||
    typeof end !== "number" ||
    !Number.isInteger(end)
  ) {
    return undefined;
  }
  return { source, start, end };
}

function normalizeActivityTiming(raw: unknown): MessageActivityTiming | undefined {
  if (!isRecord(raw)) {
    return undefined;
  }
  const timing: MessageActivityTiming = {};
  const startedAt = stringOr(raw.startedAt);
  if (startedAt !== "") {
    timing.startedAt = startedAt;
  }
  const endedAt = stringOr(raw.endedAt);
  if (endedAt !== "") {
    timing.endedAt = endedAt;
  }
  const durationMs = optionalNumber(raw.durationMs);
  if (durationMs !== undefined) {
    timing.durationMs = durationMs;
  }
  return timing.startedAt !== undefined ||
    timing.endedAt !== undefined ||
    timing.durationMs !== undefined
    ? timing
    : undefined;
}

function normalizeActivityMetadata(raw: unknown): MessageActivityMetadata | undefined {
  if (!isRecord(raw)) {
    return undefined;
  }
  const metadata: MessageActivityMetadata = {};
  const kind = stringOr(raw.kind);
  if (kind !== "") {
    metadata.kind = kind;
  }
  const label = stringOr(raw.label);
  if (label !== "") {
    metadata.label = label;
  }
  const icon = stringOr(raw.icon);
  if (icon !== "") {
    metadata.icon = icon;
  }
  const group = stringOr(raw.group);
  if (group !== "") {
    metadata.group = group;
  }
  return metadata.kind !== undefined ||
    metadata.label !== undefined ||
    metadata.icon !== undefined ||
    metadata.group !== undefined
    ? metadata
    : undefined;
}

function normalizeActivityEntry(raw: unknown): MessageActivityEntry | null {
  if (!isRecord(raw)) {
    return null;
  }
  const id = stringOr(raw.id);
  const kind = stringOr(raw.kind);
  if (id === "" || kind === "") {
    return null;
  }
  const entry: MessageActivityEntry = {
    id,
    kind,
    round: numberOr(raw.round, 0),
    placement: stringOr(raw.placement),
  };
  const range = normalizeActivityRange(raw.range);
  if (range !== undefined) {
    entry.range = range;
  }
  const timing = normalizeActivityTiming(raw.timing);
  if (timing !== undefined) {
    entry.timing = timing;
  }
  const metadata = normalizeActivityMetadata(raw.metadata);
  if (metadata !== undefined) {
    entry.metadata = metadata;
  }
  return entry;
}

function normalizeActivityEntries(raw: unknown): MessageActivityEntry[] {
  const entries: MessageActivityEntry[] = [];
  for (const item of Array.isArray(raw) ? raw : []) {
    const entry = normalizeActivityEntry(item);
    if (entry !== null) {
      entries.push(entry);
    }
  }
  return entries;
}

function normalizeActivityRound(raw: unknown): MessageActivityRound | null {
  if (!isRecord(raw)) {
    return null;
  }
  const number = raw.number;
  const boundary = stringOr(raw.boundary);
  if (
    typeof number !== "number" ||
    !Number.isInteger(number) ||
    number < 1 ||
    boundary === ""
  ) {
    return null;
  }
  const round: MessageActivityRound = { number, boundary };
  const timing = normalizeActivityTiming(raw.timing);
  if (timing !== undefined) {
    round.timing = timing;
  }
  return round;
}

function normalizeActivityRounds(raw: unknown): MessageActivityRound[] {
  const rounds: MessageActivityRound[] = [];
  for (const item of Array.isArray(raw) ? raw : []) {
    const round = normalizeActivityRound(item);
    if (round !== null) {
      rounds.push(round);
    }
  }
  return rounds;
}

function normalizeMessageActivity(raw: unknown): MessageActivity | undefined {
  if (!isRecord(raw)) {
    return undefined;
  }
  const version = raw.version;
  if (typeof version !== "number" || !Number.isInteger(version) || version < 1) {
    return undefined;
  }
  return {
    version,
    entries: normalizeActivityEntries(raw.entries),
    rounds: normalizeActivityRounds(raw.rounds),
  };
}

function normalizeMessage(raw: Message): Message {
  const partial = raw as Message & { stats?: unknown; reasoning?: unknown; toolCalls?: unknown };
  const activity = normalizeMessageActivity(partial.activity);
  const normalized: Message = {
    ...raw,
    reasoning: stringOr(partial.reasoning),
    toolCalls: normalizeMessageToolCalls(partial.toolCalls),
    stats: normalizeMessageStats(partial.stats),
  };
  if (activity !== undefined) {
    normalized.activity = activity;
  } else {
    delete normalized.activity;
  }
  return normalized;
}

function normalizeCostSummary(raw: unknown): CostSummary {
  const object = isRecord(raw) ? raw : {};
  const cost: CostSummary = {
    pricedCalls: numberOr(object.pricedCalls, 0),
    unpricedCalls: numberOr(object.unpricedCalls, 0),
  };
  const costMicros = optionalNumber(object.costMicros);
  if (costMicros !== undefined) {
    cost.costMicros = costMicros;
  }
  return cost;
}

function normalizeModelRefs(raw: unknown): ModelRef[] {
  return recordsOf(raw).map((item) => ({
    kind: stringOr(item.kind),
    profileId: stringOr(item.profileId),
    model: stringOr(item.model),
  }));
}

function emptyOverallUsage(): OverallUsage {
  return {
    models: [],
    llmTokens: normalizeTokenStats(null),
    llmTokensKnown: false,
    llmCalls: 0,
    llmMs: 0,
    decisionCalls: 0,
    decisionTokens: normalizeTokenStats(null),
    decisionTokensKnown: false,
    decisionMs: 0,
    toolCalls: 0,
    toolFailed: 0,
    toolMs: 0,
    sttRequests: 0,
    sttFailed: 0,
    sttMs: 0,
    audioInMs: 0,
    ttsPhrases: 0,
    ttsFailed: 0,
    ttsMs: 0,
    charsIn: 0,
    audioOutMs: 0,
    failedCalls: 0,
    cancelledCalls: 0,
    cost: normalizeCostSummary(null),
  };
}

function normalizeOverallUsage(raw: unknown): OverallUsage {
  if (!isRecord(raw)) {
    return emptyOverallUsage();
  }
  const overall: OverallUsage = {
    models: normalizeModelRefs(raw.models),
    llmTokens: normalizeTokenStats(raw.llmTokens),
    llmTokensKnown: booleanOr(raw.llmTokensKnown, false),
    llmCalls: numberOr(raw.llmCalls, 0),
    llmMs: numberOr(raw.llmMs, 0),
    decisionCalls: numberOr(raw.decisionCalls, 0),
    decisionTokens: normalizeTokenStats(raw.decisionTokens),
    decisionTokensKnown: booleanOr(raw.decisionTokensKnown, false),
    decisionMs: numberOr(raw.decisionMs, 0),
    toolCalls: numberOr(raw.toolCalls, 0),
    toolFailed: numberOr(raw.toolFailed, 0),
    toolMs: numberOr(raw.toolMs, 0),
    sttRequests: numberOr(raw.sttRequests, 0),
    sttFailed: numberOr(raw.sttFailed, 0),
    sttMs: numberOr(raw.sttMs, 0),
    audioInMs: numberOr(raw.audioInMs, 0),
    ttsPhrases: numberOr(raw.ttsPhrases, 0),
    ttsFailed: numberOr(raw.ttsFailed, 0),
    ttsMs: numberOr(raw.ttsMs, 0),
    charsIn: numberOr(raw.charsIn, 0),
    audioOutMs: numberOr(raw.audioOutMs, 0),
    failedCalls: numberOr(raw.failedCalls, 0),
    cancelledCalls: numberOr(raw.cancelledCalls, 0),
    cost: normalizeCostSummary(raw.cost),
  };
  const decodeTokensPerSecond = optionalNumber(raw.decodeTokensPerSecond);
  if (decodeTokensPerSecond !== undefined) {
    overall.decodeTokensPerSecond = decodeTokensPerSecond;
  }
  const avgTtftMs = optionalNumber(raw.avgTtftMs);
  if (avgTtftMs !== undefined) {
    overall.avgTtftMs = avgTtftMs;
  }
  const ttftTtsMs = optionalNumber(raw.ttftTtsMs);
  if (ttftTtsMs !== undefined) {
    overall.ttftTtsMs = ttftTtsMs;
  }
  return overall;
}

function normalizeProfileUsage(raw: Loose): ProfileUsage {
  const profile: ProfileUsage = {
    kind: stringOr(raw.kind),
    profileId: stringOr(raw.profileId),
    model: stringOr(raw.model),
    calls: numberOr(raw.calls, 0),
    failedCalls: numberOr(raw.failedCalls, 0),
    cancelledCalls: numberOr(raw.cancelledCalls, 0),
    tokens: normalizeTokenStats(raw.tokens),
    tokensKnown: booleanOr(raw.tokensKnown, false),
    timeMs: numberOr(raw.timeMs, 0),
    audioInMs: numberOr(raw.audioInMs, 0),
    charsIn: numberOr(raw.charsIn, 0),
    audioOutMs: numberOr(raw.audioOutMs, 0),
    cost: normalizeCostSummary(raw.cost),
  };
  const decodeTokensPerSecond = optionalNumber(raw.decodeTokensPerSecond);
  if (decodeTokensPerSecond !== undefined) {
    profile.decodeTokensPerSecond = decodeTokensPerSecond;
  }
  const avgTtftMs = optionalNumber(raw.avgTtftMs);
  if (avgTtftMs !== undefined) {
    profile.avgTtftMs = avgTtftMs;
  }
  return profile;
}

function normalizeUsageSummary(raw: unknown): UsageSummary {
  if (!isRecord(raw)) {
    return { overall: emptyOverallUsage(), profiles: [], unattributed: [] };
  }
  return {
    overall: normalizeOverallUsage(raw.overall),
    profiles: recordsOf(raw.profiles).map(normalizeProfileUsage),
    unattributed: recordsOf(raw.unattributed).map(normalizeMessageKindUsage),
  };
}

function optionalNullableNumber(value: unknown): number | null | undefined {
  if (value === null) {
    return null;
  }
  return optionalNumber(value);
}

function normalizeDecisionDetail(raw: unknown): DecisionDetail | null {
  if (!isRecord(raw)) {
    return null;
  }
  const detail: DecisionDetail = {
    questionKey: stringOr(raw.questionKey),
    effective: stringOr(raw.effective),
  };
  const modelChoice = stringOr(raw.modelChoice);
  if (modelChoice !== "") {
    detail.modelChoice = modelChoice;
  }
  const confidence = optionalNullableNumber(raw.confidence);
  if (confidence !== undefined) {
    detail.confidence = confidence;
  }
  const threshold = optionalNullableNumber(raw.threshold);
  if (threshold !== undefined) {
    detail.threshold = threshold;
  }
  if (isRecord(raw.probabilities)) {
    const probabilities: Record<string, number> = {};
    for (const [key, value] of Object.entries(raw.probabilities)) {
      if (typeof value === "number" && Number.isFinite(value)) {
        probabilities[key] = value;
      }
    }
    if (Object.keys(probabilities).length > 0) {
      detail.probabilities = probabilities;
    }
  }
  const refusal = stringOr(raw.refusal);
  if (refusal !== "") {
    detail.refusal = refusal;
  }
  const responseId = stringOr(raw.responseId);
  if (responseId !== "") {
    detail.responseId = responseId;
  }
  const model = stringOr(raw.model);
  if (model !== "") {
    detail.model = model;
  }
  const provider = stringOr(raw.provider);
  if (provider !== "") {
    detail.provider = provider;
  }
  const fallback = stringOr(raw.fallback);
  if (fallback !== "") {
    detail.fallback = fallback;
  }
  const responseJson = stringOr(raw.responseJson);
  if (responseJson !== "") {
    detail.responseJson = responseJson;
  }
  return detail;
}

function normalizeDecisionCall(raw: Loose): DecisionCall {
  const call: DecisionCall = {
    recordId: stringOr(raw.recordId),
    occurredAt: stringOr(raw.occurredAt),
    outcome: stringOr(raw.outcome),
    durationMs: numberOr(raw.durationMs, 0),
    tokens: normalizeTokenStats(raw.tokens),
    tokensKnown: booleanOr(raw.tokensKnown, false),
  };
  const costMicros = optionalNullableNumber(raw.costMicros);
  if (costMicros !== undefined) {
    call.costMicros = costMicros;
  }
  const detail = normalizeDecisionDetail(raw.detail);
  if (detail !== null) {
    call.detail = detail;
  }
  return call;
}

function normalizeMessageKindUsage(raw: Loose): MessageKindUsage {
  const usage: MessageKindUsage = {
    kind: stringOr(raw.kind) as MessageKindUsage["kind"],
    profileId: stringOr(raw.profileId),
    model: stringOr(raw.model),
    calls: numberOr(raw.calls, 0),
    failedCalls: numberOr(raw.failedCalls, 0),
    cancelledCalls: numberOr(raw.cancelledCalls, 0),
    tokens: normalizeTokenStats(raw.tokens),
    tokensKnown: booleanOr(raw.tokensKnown, false),
    timeMs: numberOr(raw.timeMs, 0),
    audioInMs: numberOr(raw.audioInMs, 0),
    charsIn: numberOr(raw.charsIn, 0),
    audioOutMs: numberOr(raw.audioOutMs, 0),
    cost: normalizeCostSummary(raw.cost),
  };
  const avgTtftMs = optionalNullableNumber(raw.avgTtftMs);
  if (avgTtftMs !== undefined) {
    usage.avgTtftMs = avgTtftMs;
  }
  const decisions = recordsOf(raw.decisions).map(normalizeDecisionCall);
  if (decisions.length > 0) {
    usage.decisions = decisions;
  }
  return usage;
}

function normalizeUsageMessage(raw: Loose): UsageMessage {
  const reply = normalizeMessageStats(raw.reply);
  const message: UsageMessage = {
    messageId: stringOr(raw.messageId),
    role: stringOr(raw.role),
    status: stringOr(raw.status),
    createdAt: stringOr(raw.createdAt),
    text: stringOr(raw.text),
    groups: recordsOf(raw.groups).map(normalizeMessageKindUsage),
  };
  if (reply !== null) {
    message.reply = reply;
  }
  return message;
}

function normalizeUsageMessagesPage(raw: unknown): UsageMessagesPage {
  if (!isRecord(raw)) {
    return { messages: [], olderCursor: "", newerCursor: "" };
  }
  return {
    messages: recordsOf(raw.messages).map(normalizeUsageMessage),
    olderCursor: stringOr(raw.olderCursor),
    newerCursor: stringOr(raw.newerCursor),
  };
}

function normalizeHistoryPage(raw: unknown): HistoryPage {
  if (!isRecord(raw)) {
    return { messages: [], olderCursor: "", newerCursor: "", context: null };
  }
  return {
    messages: recordsOf(raw.messages).map((item) =>
      normalizeMessage(item as unknown as Message),
    ),
    olderCursor: stringOr(raw.olderCursor),
    newerCursor: stringOr(raw.newerCursor),
    context: normalizeContext(raw.context),
  };
}

export function createWailsBackend(): Backend {
  return {
    async sendMessage(text) {
      return (await loadChatService()).SendMessage(text);
    },

    async getHistory(cursor, direction, limit) {
      const service = await loadChatService();
      const fn = (service as unknown as Record<string, unknown>).GetHistory;
      if (typeof fn !== "function") {
        throw new Error(
          "ChatService.GetHistory is missing from generated bindings: run `wails3 generate bindings`",
        );
      }
      const raw = await (fn as (c: string, d: string, l: number) => Promise<unknown>).call(
        service,
        cursor,
        direction,
        limit,
      );
      return normalizeHistoryPage(raw);
    },

    async cancelReply(replyID) {
      await (await loadChatService()).CancelReply(replyID);
    },

    async getSettings() {
      return normalizeSettings(await (await loadSettingsService()).GetSettings());
    },

    async updateDefaultModel(args) {
      await (await loadSettingsService()).UpdateDefaultModel(args);
    },

    async selectSTTProfile(id) {
      await settingsCall("SelectSTTProfile", id);
    },

    async selectTTSProfile(id) {
      await settingsCall("SelectTTSProfile", id);
    },

    async updatePlaybackVolume(volume) {
      await settingsCall("UpdatePlaybackVolume", volume);
    },

    async updateTTSVoice(voice) {
      await settingsCall("UpdateTTSVoice", voice);
    },

    async updateBargeIn(enabled) {
      await settingsCall("UpdateBargeIn", enabled);
    },

    async updateNoiseSuppression(enabled) {
      await settingsCall("UpdateNoiseSuppression", enabled);
    },

    async updateNoiseSuppressionDb(db) {
      await settingsCall("UpdateNoiseSuppressionDb", db);
    },

    async updateMicSensitivityDb(db) {
      await settingsCall("UpdateMicSensitivityDb", db);
    },

    async updateFragmentSilenceMs(ms) {
      await settingsCall("UpdateFragmentSilenceMs", ms);
    },

    async updateSendSilenceMs(ms) {
      await settingsCall("UpdateSendSilenceMs", ms);
    },

    async updateTTSPhraseLimitRunes(runes) {
      await settingsCall("UpdateTTSPhraseLimitRunes", runes);
    },

    async updatePreserveThinking(enabled) {
      await settingsCall("UpdatePreserveThinking", enabled);
    },

    async updateMicrophoneEnabled(enabled) {
      await settingsCall("UpdateMicrophoneEnabled", enabled);
    },

    async updateLilyVoiceEnabled(enabled) {
      await settingsCall("UpdateLilyVoiceEnabled", enabled);
    },

    async selectAudioInputDevice(id) {
      await settingsCall("SelectAudioInputDevice", id);
    },

    async selectAudioOutputDevice(id) {
      await settingsCall("SelectAudioOutputDevice", id);
    },

    async selectArbiterProfile(id) {
      await settingsCall("SelectArbiterProfile", id);
    },

    async updateArbiterSystemPrompt(prompt) {
      await settingsCall("UpdateArbiterSystemPrompt", prompt);
    },

    async updateArbiterRetortPrompt(prompt) {
      await settingsCall("UpdateArbiterRetortPrompt", prompt);
    },

    async getProfiles() {
      const snapshot = await profilesCall<ProfilesSnapshot>("GetProfiles");
      return normalizeProfilesSnapshot(snapshot);
    },

    async createProfile(input) {
      return normalizeProfile(await profilesCall<EngineProfile>("CreateProfile", input));
    },

    async updateProfile(input) {
      return normalizeProfile(await profilesCall<EngineProfile>("UpdateProfile", input));
    },

    async deleteProfile(kind, id) {
      await profilesCall<void>("DeleteProfile", kind, id);
    },

    async setSecret(ref, value) {
      return normalizeSecretStatus(await profilesCall<SecretStatus>("SetSecret", ref, value));
    },

    async clearSecret(ref) {
      return normalizeSecretStatus(await profilesCall<SecretStatus>("ClearSecret", ref));
    },

    async getToolsEnabled() {
      return (await toolsCall<unknown>("GetToolsEnabled")) === true;
    },

    async setToolsEnabled(enabled) {
      return (await toolsCall<unknown>("SetToolsEnabled", enabled)) === true;
    },

    async getMCPServers() {
      return normalizeMCPSnapshot(await mcpCall<unknown>("GetMCPServers"));
    },

    async reloadMCP() {
      return normalizeMCPSnapshot(await mcpCall<unknown>("ReloadMCP"));
    },

    async confirmMCPTrust(id, fingerprint) {
      return normalizeMCPSnapshot(
        await mcpCall<unknown>("ConfirmMCPTrust", id, fingerprint),
      );
    },

    async reconnectMCP(id) {
      return normalizeMCPSnapshot(await mcpCall<unknown>("ReconnectMCP", id));
    },

    async setMCPServerEnabled(id, enabled) {
      return normalizeMCPSnapshot(
        await mcpCall<unknown>("SetMCPServerEnabled", id, enabled),
      );
    },

    async setMCPToolEnabled(toolID, enabled) {
      return normalizeMCPSnapshot(
        await mcpCall<unknown>("SetMCPToolEnabled", toolID, enabled),
      );
    },

    async getInstructions() {
      return normalizeInstructions(await instructionsCall<unknown>("GetInstructions"));
    },

    async createInstruction(name, content, enabled) {
      return normalizeInstructions(
        await instructionsCall<unknown>("CreateInstruction", name, content, enabled),
      );
    },

    async updateInstruction(id, name, content, enabled) {
      return normalizeInstructions(
        await instructionsCall<unknown>("UpdateInstruction", id, name, content, enabled),
      );
    },

    async deleteInstruction(id) {
      return normalizeInstructions(await instructionsCall<unknown>("DeleteInstruction", id));
    },

    async reorderInstructions(ids) {
      return normalizeInstructions(
        await instructionsCall<unknown>("ReorderInstructions", ids),
      );
    },

    async setMicIntent(sequence, enabled) {
      if (!voiceBindingsAvailable()) {
        return false;
      }
      const service = await loadVoiceService();
      const fn = (service as unknown as Record<string, unknown>).SetMicIntent;
      if (typeof fn !== "function") {
        throw new Error(
          "VoiceService.SetMicIntent is missing from generated bindings: run `wails3 generate bindings`",
        );
      }
      const applied = await (fn as (seq: number, enabled: boolean) => Promise<boolean>).call(
        service,
        sequence,
        enabled,
      );
      return applied === true;
    },

    async getVoiceStatus() {
      if (!voiceBindingsAvailable()) {
        return { ...UNAVAILABLE_VOICE_STATUS };
      }
      const status = await (await loadVoiceService()).GetVoiceStatus();
      return {
        state: status.state,
        available: status.available,
        micEnabled: status.micEnabled,
        playbackMessageId: status.playbackMessageId ?? "",
        volume: status.volume,
        draft: normalizeVoiceDraft(status.draft),
      };
    },

    async getVoiceDraft() {
      if (!voiceBindingsAvailable()) {
        return idleVoiceDraft();
      }
      const service = await loadVoiceService();
      if (typeof service.GetVoiceDraft !== "function") {
        return idleVoiceDraft();
      }
      return normalizeVoiceDraft(await service.GetVoiceDraft());
    },

    async dismissVoiceDraft() {
      if (!voiceBindingsAvailable()) {
        return;
      }
      const service = await loadVoiceService();
      if (typeof service.DismissVoiceDraft !== "function") {
        return;
      }
      await service.DismissVoiceDraft();
    },

    async setVoiceVolume(volume) {
      if (!voiceBindingsAvailable()) {
        return;
      }
      await (await loadVoiceService()).SetVolume(volume);
    },

    async stopPlayback(messageId) {
      if (!voiceBindingsAvailable()) {
        return;
      }
      await voiceCall("StopPlayback", messageId);
    },

    async getAudioDevices() {
      if (!voiceBindingsAvailable()) {
        return { ...UNAVAILABLE_AUDIO_DEVICES };
      }
      const service = await loadVoiceService();
      const fn = (service as unknown as Record<string, unknown>).GetAudioDevices;
      if (typeof fn !== "function") {
        return { ...UNAVAILABLE_AUDIO_DEVICES };
      }
      const devices = await (fn as () => Promise<Partial<AudioDevices>>).call(service);
      return {
        available: devices.available ?? false,
        inputs: (devices.inputs ?? []).map(normalizeAudioDevice),
        outputs: (devices.outputs ?? []).map(normalizeAudioDevice),
      };
    },

    async startMicMonitor(deviceId) {
      if (!voiceBindingsAvailable()) {
        return;
      }
      await voiceCall("StartMicMonitor", deviceId);
    },

    async stopMicMonitor() {
      if (!voiceBindingsAvailable()) {
        return;
      }
      const service = await loadVoiceService();
      const fn = (service as unknown as Record<string, unknown>).StopMicMonitor;
      if (typeof fn !== "function") {
        return;
      }
      await (fn as () => Promise<void>).call(service);
    },

    async getUsageSummary() {
      const service = await loadUsageService();
      const fn = (service as unknown as Record<string, unknown>).GetUsageSummary;
      if (typeof fn !== "function") {
        throw new Error(
          "UsageService.GetUsageSummary is missing from generated bindings: run `wails3 generate bindings`",
        );
      }
      const raw = await (fn as () => Promise<unknown>).call(service);
      return normalizeUsageSummary(raw);
    },

    async getUsageMessages(cursor, direction, limit) {
      const service = await loadUsageService();
      const fn = (service as unknown as Record<string, unknown>).GetUsageMessages;
      if (typeof fn !== "function") {
        throw new Error(
          "UsageService.GetUsageMessages is missing from generated bindings: run `wails3 generate bindings`",
        );
      }
      const raw = await (
        fn as (c: string, d: PageDirection, l: number) => Promise<unknown>
      ).call(service, cursor, direction, limit);
      return normalizeUsageMessagesPage(raw);
    },

    async openJournal(bounds) {
      await journalCall<void>("OpenJournal", bounds ?? null);
    },

    async getJournalInfo() {
      return normalizeJournalInfo(await journalCall<unknown>("GetJournalInfo"));
    },

    async readJournalTail(req) {
      return normalizeJournalTail(await journalCall<unknown>("ReadJournalTail", req), req.source);
    },

    async readJournalSince(req) {
      return normalizeJournalBatch(await journalCall<unknown>("ReadJournalSince", req));
    },

    async setRecordingLevel(level) {
      return normalizeRecordingLevelResult(
        await journalCall<unknown>("SetRecordingLevel", level),
        level,
      );
    },

    async openJournalLocation(source) {
      await journalCall<void>("OpenJournalLocation", source);
    },

    onReplyEvent(handler) {
      const offStarted = Events.On("reply.started", (ev) => {
        const data = ev.data as ReplyStartedPayload;
        handler({ kind: "started", messageId: data.messageId });
      });
      const offDelta = Events.On("reply.delta", (ev) => {
        const data = ev.data as ReplyDeltaPayload;
        handler({ kind: "delta", messageId: data.messageId, delta: data.delta });
      });
      const offReasoning = Events.On("reply.reasoning", (ev) => {
        const data = ev.data as ReplyReasoningPayload;
        handler({ kind: "reasoning", messageId: data.messageId, delta: data.delta });
      });
      const offTool = Events.On("reply.tool", (ev) => {
        const data = ev.data as ReplyToolCallPayload;
        handler({
          kind: "tool",
          messageId: data.messageId,
          call: normalizeMessageToolCall(data.call),
        });
      });
      const offActivity = Events.On("reply.activity", (ev) => {
        const data = ev.data as ReplyActivityPayload;
        const entries = normalizeActivityEntries(data.entries);
        const rounds = normalizeActivityRounds(data.rounds);
        if (entries.length === 0 && rounds.length === 0) {
          return;
        }
        handler({ kind: "activity", messageId: data.messageId, entries, rounds });
      });
      const offDone = Events.On("reply.done", (ev) => {
        const data = ev.data as ReplyDonePayload;
        const stats = normalizeMessageStats(data.stats);
        handler({
          kind: "done",
          messageId: data.messageId,
          text: data.text,
          ...(stats ? { stats } : {}),
        });
      });
      const offFailed = Events.On("reply.failed", (ev) => {
        const data = ev.data as ReplyFailedPayload;
        const stats = normalizeMessageStats(data.stats);
        handler({
          kind: "failed",
          messageId: data.messageId,
          error: data.error,
          ...(stats ? { stats } : {}),
        });
      });
      const offCancelled = Events.On("reply.cancelled", (ev) => {
        const data = ev.data as ReplyCancelledPayload;
        const stats = normalizeMessageStats(data.stats);
        handler({
          kind: "cancelled",
          messageId: data.messageId,
          ...(stats ? { stats } : {}),
        });
      });

      return () => {
        offStarted();
        offDelta();
        offReasoning();
        offTool();
        offActivity();
        offDone();
        offFailed();
        offCancelled();
      };
    },

    onVoiceState(handler) {
      return Events.On("voice.state", (ev) => {
        const data = ev.data as VoiceStatePayload;
        const event: VoiceStateEvent = {
          state: data.state,
          sessionId: data.sessionId,
          micEnabled: data.micEnabled,
          playbackMessageId: data.playbackMessageId ?? "",
          ...(data.error ? { error: data.error } : {}),
        };
        handler(event);
      });
    },

    onVoiceDraft(handler) {
      return Events.On("voice.draft", (ev) => {
        const data = ev.data as VoiceDraftPayload;
        if (!isRecord(data)) {
          return;
        }
        handler(normalizeVoiceDraft(data));
      });
    },

    onVoiceTranscript(handler) {
      return Events.On("voice.transcript", (ev) => {
        const data = ev.data as VoiceTranscriptPayload;
        const event: VoiceTranscriptEvent = { text: data.text };
        handler(event);
      });
    },

    onVoiceInterruption(handler) {
      return Events.On("voice.interruption", (ev) => {
        const data = ev.data as VoiceInterruptionPayload;
        const event: VoiceInterruptionEvent = {
          sessionId: data.sessionId,
          decision: data.decision,
          transcript: data.transcript,
        };
        handler(event);
      });
    },

    onVoiceMicLevel(handler) {
      return Events.On("voice.micLevel", (ev) => {
        const data = ev.data as VoiceMicLevelPayload;
        const inputDbfs =
          typeof data.inputDbfs === "number" && Number.isFinite(data.inputDbfs)
            ? data.inputDbfs
            : undefined;
        const processed =
          typeof data.processed === "boolean" ? data.processed : undefined;
        const event: VoiceMicLevelEvent = {
          level: typeof data.level === "number" && Number.isFinite(data.level) ? data.level : 0,
          ...(inputDbfs !== undefined ? { inputDbfs } : {}),
          ...(processed !== undefined ? { processed } : {}),
          ...(data.error ? { error: data.error } : {}),
        };
        handler(event);
      });
    },
  };
}
