// Backend implementation over generated Wails bindings + runtime events.
//
// Bindings (`wails3 generate bindings`) live in frontend/bindings/:
//   - github.com/lynvael/Lily/internal/ui/chatservice.js
//   - github.com/lynvael/Lily/internal/ui/settingsservice.js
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
  Backend,
  Conversation,
  ConversationSummary,
  ConversationCreatedEvent,
  InterruptionDecision,
  Settings,
  UpdateDefaultModelArgs,
  VoiceInterruptionEvent,
  VoiceState,
  VoiceStateEvent,
  VoiceStatus,
  VoiceTranscriptEvent,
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
  UpdatePlaybackVolume(volume: number): Promise<void>;
  UpdateTTSVoice(voice: string): Promise<void>;
  UpdateBargeIn(enabled: boolean): Promise<void>;
}

interface VoiceServiceModule {
  EnableMic(conversationID: string): Promise<void>;
  DisableMic(): Promise<void>;
  GetVoiceStatus(): Promise<VoiceStatus>;
  SetVolume(volume: number): Promise<void>;
}

const chatServiceModules = import.meta.glob<ChatServiceModule>(
  "../../bindings/**/chatservice.js",
);
const settingsServiceModules = import.meta.glob<SettingsServiceModule>(
  "../../bindings/**/settingsservice.js",
);
const voiceServiceModules = import.meta.glob<VoiceServiceModule>(
  "../../bindings/**/voiceservice.js",
);

export function wailsBindingsAvailable(): boolean {
  return (
    Object.keys(chatServiceModules).length > 0 && Object.keys(settingsServiceModules).length > 0
  );
}

function voiceBindingsAvailable(): boolean {
  return Object.keys(voiceServiceModules).length > 0;
}

let chatServicePromise: Promise<ChatServiceModule> | null = null;
let settingsServicePromise: Promise<SettingsServiceModule> | null = null;
let voiceServicePromise: Promise<VoiceServiceModule> | null = null;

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

function loadVoiceService(): Promise<VoiceServiceModule> {
  voiceServicePromise ??= firstLoader(voiceServiceModules, "VoiceService")();
  return voiceServicePromise;
}

const UNAVAILABLE_VOICE_STATUS: VoiceStatus = {
  state: "idle",
  available: false,
  micEnabled: false,
  volume: 1,
};

const MISSING_VOICE_BINDINGS =
  "VoiceService bindings not found in frontend/bindings: run `wails3 generate bindings`";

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

// The voice DTO fields are optional until the Go side ships them; fill
// defaults so an older backend still yields a complete Settings object.
function normalizeSettings(raw: Settings): Settings {
  const settings = raw as Partial<Settings> & Pick<Settings, "defaultModel">;
  const defaultModel = settings.defaultModel;
  return {
    defaultModel: {
      ...defaultModel,
      params: {
        ...defaultModel.params,
        stop: defaultModel.params?.stop ?? [],
      },
    },
    sttProfile: settings.sttProfile ?? "",
    ttsProfile: settings.ttsProfile ?? "",
    playbackVolume:
      typeof settings.playbackVolume === "number" ? settings.playbackVolume : 1,
    ttsVoice: settings.ttsVoice ?? "",
    bargeIn: settings.bargeIn ?? false,
    llmProfiles: settings.llmProfiles ?? [],
    sttProfiles: settings.sttProfiles ?? [],
    ttsProfiles: settings.ttsProfiles ?? [],
  };
}

// Event payloads (ReplyDeltaPayload etc. from models.js);
// field names are JSON tags from internal/ui/dto.go.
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
interface ConversationCreatedPayload {
  conversationId: string;
  title: string;
}
interface VoiceStatePayload {
  state: VoiceState;
  sessionId: string;
  conversationId: string;
  micEnabled: boolean;
  error?: string;
}
interface VoiceTranscriptPayload {
  conversationId: string;
  text: string;
}
interface VoiceInterruptionPayload {
  sessionId: string;
  conversationId: string;
  decision: InterruptionDecision;
  transcript: string;
  emotion?: string;
  style?: string;
  retort?: string;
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

    async enableMic(conversationID) {
      if (!voiceBindingsAvailable()) {
        throw new Error(MISSING_VOICE_BINDINGS);
      }
      await (await loadVoiceService()).EnableMic(conversationID);
    },

    async disableMic() {
      if (!voiceBindingsAvailable()) {
        return;
      }
      await (await loadVoiceService()).DisableMic();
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
        volume: status.volume,
      };
    },

    async setVoiceVolume(volume) {
      if (!voiceBindingsAvailable()) {
        return;
      }
      await (await loadVoiceService()).SetVolume(volume);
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

    onConversationCreated(handler) {
      return Events.On("conversation.created", (ev) => {
        const data = ev.data as ConversationCreatedPayload;
        const event: ConversationCreatedEvent = {
          conversationId: data.conversationId,
          title: data.title,
        };
        handler(event);
      });
    },

    onVoiceState(handler) {
      return Events.On("voice.state", (ev) => {
        const data = ev.data as VoiceStatePayload;
        const event: VoiceStateEvent = {
          state: data.state,
          sessionId: data.sessionId,
          conversationId: data.conversationId,
          micEnabled: data.micEnabled,
          ...(data.error ? { error: data.error } : {}),
        };
        handler(event);
      });
    },

    onVoiceTranscript(handler) {
      return Events.On("voice.transcript", (ev) => {
        const data = ev.data as VoiceTranscriptPayload;
        const event: VoiceTranscriptEvent = {
          conversationId: data.conversationId,
          text: data.text,
        };
        handler(event);
      });
    },

    onVoiceInterruption(handler) {
      return Events.On("voice.interruption", (ev) => {
        const data = ev.data as VoiceInterruptionPayload;
        const event: VoiceInterruptionEvent = {
          sessionId: data.sessionId,
          conversationId: data.conversationId,
          decision: data.decision,
          transcript: data.transcript,
          ...(data.emotion ? { emotion: data.emotion } : {}),
          ...(data.style ? { style: data.style } : {}),
          ...(data.retort ? { retort: data.retort } : {}),
        };
        handler(event);
      });
    },
  };
}
