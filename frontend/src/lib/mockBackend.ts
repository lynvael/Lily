// In-memory mock backend for browser development without Go (dev server or
// VITE_BACKEND=mock). Loaded lazily and excluded from production builds without
// VITE_BACKEND=mock. Data is not persisted.
// Mirrors the real bindings contract (see lib/backend.ts).
//
// Demo triggers in message text:
//   "/fail ..." — the reply ends with an error (checks error UI);
//   "/slow ..." — a slow stream (checks the indicator and cancellation);
//   "/new [title]" — creates a conversation and emits conversation.created
//                    (the origin reply keeps streaming in its conversation).
//
// Voice is simulated while the microphone is on: a timer-driven loop walks
// listening → capturing → transcribing → thinking → speaking → listening and
// emits voice.transcript; events and bound methods match VoiceService.

import type {
  Backend,
  Conversation,
  ConversationCreatedEvent,
  ConversationSummary,
  GenerationParams,
  Message,
  ReplyEventDTO,
  Settings,
  UpdateDefaultModelArgs,
  VoiceInterruptionEvent,
  VoiceState,
  VoiceStateEvent,
  VoiceStatus,
  VoiceTranscriptEvent,
} from "./backend";

const LATENCY_MS = 180;
const VOICE_LATENCY_MS = 60;
const MAX_TTS_VOICE_LENGTH = 100;

const CANNED_REPLIES = [
  "Hi! I'm Lily — a text and voice assistant.\n\nThe frontend is currently running on the mock backend: replies are generated locally to test the interface. Once bindings and Go services are ready, the connection switches over automatically.",
  "Got it. This is a demo reply: no real LLM call happens here.\n\nThe next step is voice controls and real providers via SettingsService.",
  "Good question! On the mock backend I answer with canned text, but streaming, cancellation and message statuses work for real — the same mock emits the events.",
];

const DEMO_VOICE_PHRASES = [
  "Hello Lily, can you hear me?",
  "Tell me something interesting.",
  "What can you do in voice mode?",
];

const VOICE_LISTEN_MS = 1600;
const VOICE_CAPTURE_MS = 1100;
const VOICE_TRANSCRIBE_MS = 900;
const VOICE_THINK_MS = 1100;
const VOICE_SPEAK_MS = 1800;

/** Mirrors conversation/domain.DefaultGenerationParams(). */
const DEFAULT_PARAMS: GenerationParams = {
  temperature: 0.7,
  topP: 1,
  topK: 0,
  maxTokens: 2048,
  presencePenalty: 0,
  frequencyPenalty: 0,
  stop: [],
  seed: null,
};

const DEFAULT_SETTINGS: Settings = {
  defaultModel: {
    llmProfileId: "llm-openai-gpt-4o-mini",
    systemPrompt: "You are Lily, a friendly assistant. Keep answers short and to the point.",
    params: structuredClone(DEFAULT_PARAMS),
  },
  sttProfile: "",
  ttsProfile: "",
  playbackVolume: 1,
  ttsVoice: "",
  bargeIn: false,
  llmProfiles: [
    {
      id: "llm-openai-gpt-4o-mini",
      model: "gpt-4o-mini",
      endpoint: "https://api.openai.com/v1",
    },
    { id: "llm-openai-gpt-4o", model: "gpt-4o", endpoint: "https://api.openai.com/v1" },
    { id: "llm-ollama-llama", model: "llama3.1", endpoint: "http://localhost:11434/v1" },
  ],
  sttProfiles: [
    { id: "stt-openai-whisper", model: "whisper-1", endpoint: "https://api.openai.com/v1" },
    {
      id: "stt-local-whisper",
      model: "whisper-large-v3",
      endpoint: "http://localhost:8000/v1",
    },
  ],
  ttsProfiles: [
    {
      id: "tts-openai-alloy",
      model: "gpt-4o-mini-tts",
      endpoint: "https://api.openai.com/v1",
    },
    { id: "tts-omnivoice-mita", model: "omnivoice", endpoint: "http://localhost:8080" },
  ],
};

interface Generation {
  cancelled: boolean;
  timer: ReturnType<typeof setTimeout> | null;
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function now(): string {
  return new Date().toISOString();
}

class MockBackend implements Backend {
  private conversations = new Map<string, Conversation>();
  private replyListeners = new Set<(event: ReplyEventDTO) => void>();
  private createdListeners = new Set<(event: ConversationCreatedEvent) => void>();
  private voiceStateListeners = new Set<(event: VoiceStateEvent) => void>();
  private voiceTranscriptListeners = new Set<(event: VoiceTranscriptEvent) => void>();
  private voiceInterruptionListeners = new Set<(event: VoiceInterruptionEvent) => void>();
  private generations = new Map<string, Generation>();
  private settings: Settings = structuredClone(DEFAULT_SETTINGS);
  private seq = 0;

  private voiceState: VoiceState = "idle";
  private micEnabled = false;
  private voiceConversationId: string | null = null;
  private voiceSessionId: string | null = null;
  private voiceVolume = DEFAULT_SETTINGS.playbackVolume;
  private voiceCycle = 0;

  constructor() {
    this.seed();
  }

  private seed(): void {
    const timestamp = now();
    const conversation: Conversation = {
      id: this.nextId("conv"),
      title: "First conversation",
      createdAt: timestamp,
      updatedAt: timestamp,
      messages: [
        {
          id: this.nextId("msg"),
          role: "user",
          content: "Hi, Lily!",
          status: "completed",
          createdAt: timestamp,
          updatedAt: timestamp,
        },
        {
          id: this.nextId("msg"),
          role: "assistant",
          content:
            "Hello! I'm Lily. This is a demo conversation on the mock backend — you can send messages, create and delete conversations and try cancelling a reply.",
          status: "completed",
          createdAt: timestamp,
          updatedAt: timestamp,
        },
      ],
    };
    this.conversations.set(conversation.id, conversation);
  }

  private nextId(prefix: string): string {
    this.seq += 1;
    return `${prefix}_mock_${this.seq}`;
  }

  private emit(event: ReplyEventDTO): void {
    for (const listener of this.replyListeners) {
      listener(event);
    }
  }

  private emitConversationCreated(event: ConversationCreatedEvent): void {
    for (const listener of this.createdListeners) {
      listener(event);
    }
  }

  private emitVoiceState(error?: string): void {
    const event: VoiceStateEvent = {
      state: this.voiceState,
      sessionId: this.voiceSessionId ?? "",
      conversationId: this.voiceConversationId ?? "",
      micEnabled: this.micEnabled,
      ...(error ? { error } : {}),
    };
    for (const listener of this.voiceStateListeners) {
      listener(event);
    }
  }

  private updateVoiceState(state: VoiceState): void {
    this.voiceState = state;
    this.emitVoiceState();
  }

  private emitVoiceTranscript(event: VoiceTranscriptEvent): void {
    for (const listener of this.voiceTranscriptListeners) {
      listener(event);
    }
  }

  private emitVoiceInterruption(event: VoiceInterruptionEvent): void {
    for (const listener of this.voiceInterruptionListeners) {
      listener(event);
    }
  }

  private sortedSummaries(): ConversationSummary[] {
    return [...this.conversations.values()]
      .map(({ id, title, updatedAt }) => ({ id, title, updatedAt }))
      .sort((a, b) => b.updatedAt.localeCompare(a.updatedAt));
  }

  async listConversations(): Promise<ConversationSummary[]> {
    await delay(LATENCY_MS);
    return this.sortedSummaries();
  }

  async createConversation(title: string): Promise<Conversation> {
    await delay(LATENCY_MS);
    const timestamp = now();
    const conversation: Conversation = {
      id: this.nextId("conv"),
      title: title.trim() || "New conversation",
      createdAt: timestamp,
      updatedAt: timestamp,
      messages: [],
    };
    this.conversations.set(conversation.id, conversation);
    return structuredClone(conversation);
  }

  async getConversation(id: string): Promise<Conversation> {
    await delay(LATENCY_MS);
    const conversation = this.conversations.get(id);
    if (!conversation) {
      throw new Error(`conversation not found: ${id}`);
    }
    return structuredClone(conversation);
  }

  async deleteConversation(id: string): Promise<void> {
    await delay(LATENCY_MS);
    this.cancel(id);
    this.conversations.delete(id);
  }

  async sendMessage(conversationID: string, text: string): Promise<string> {
    await delay(LATENCY_MS);
    const conversation = this.conversations.get(conversationID);
    if (!conversation) {
      throw new Error(`conversation not found: ${conversationID}`);
    }
    if (this.generations.has(conversationID)) {
      throw new Error("a reply is already streaming in this conversation");
    }

    const timestamp = now();
    const userMessage: Message = {
      id: this.nextId("msg"),
      role: "user",
      content: text,
      status: "completed",
      createdAt: timestamp,
      updatedAt: timestamp,
    };
    const assistantMessage: Message = {
      id: this.nextId("msg"),
      role: "assistant",
      content: "",
      status: "pending",
      createdAt: timestamp,
      updatedAt: timestamp,
    };
    conversation.messages.push(userMessage, assistantMessage);
    conversation.updatedAt = timestamp;

    this.startStreaming(conversation, assistantMessage.id, text);

    if (text.trim().startsWith("/new")) {
      const title = text.trim().replace(/^\/new\s*/, "").trim() || "New conversation";
      const created: Conversation = {
        id: this.nextId("conv"),
        title,
        createdAt: timestamp,
        updatedAt: timestamp,
        messages: [],
      };
      this.conversations.set(created.id, created);
      this.emitConversationCreated({ conversationId: created.id, title: created.title });
    }

    return assistantMessage.id;
  }

  async cancelGeneration(conversationID: string): Promise<void> {
    await delay(LATENCY_MS / 2);
    this.cancel(conversationID);
  }

  async getSettings(): Promise<Settings> {
    await delay(LATENCY_MS);
    return structuredClone(this.settings);
  }

  async updateDefaultModel(args: UpdateDefaultModelArgs): Promise<void> {
    await delay(LATENCY_MS * 2);
    // null/missing → backend default; an explicit value (including 0) is preserved.
    const p = args.params;
    this.settings = {
      ...this.settings,
      defaultModel: {
        llmProfileId: args.llmProfileId,
        systemPrompt: args.systemPrompt,
        params: {
          temperature: p.temperature ?? DEFAULT_PARAMS.temperature,
          topP: p.topP ?? DEFAULT_PARAMS.topP,
          topK: p.topK ?? DEFAULT_PARAMS.topK,
          maxTokens: p.maxTokens ?? DEFAULT_PARAMS.maxTokens,
          presencePenalty: p.presencePenalty ?? DEFAULT_PARAMS.presencePenalty,
          frequencyPenalty: p.frequencyPenalty ?? DEFAULT_PARAMS.frequencyPenalty,
          stop: p.stop ?? DEFAULT_PARAMS.stop,
          seed: p.seed ?? DEFAULT_PARAMS.seed,
        },
      },
    };
  }

  async selectSTTProfile(id: string): Promise<void> {
    await delay(LATENCY_MS);
    if (id !== "" && !this.settings.sttProfiles.some((profile) => profile.id === id)) {
      throw new Error(`STT profile not found: ${id}`);
    }
    this.settings = { ...this.settings, sttProfile: id };
  }

  async selectTTSProfile(id: string): Promise<void> {
    await delay(LATENCY_MS);
    if (id !== "" && !this.settings.ttsProfiles.some((profile) => profile.id === id)) {
      throw new Error(`TTS profile not found: ${id}`);
    }
    this.settings = { ...this.settings, ttsProfile: id };
  }

  async updatePlaybackVolume(volume: number): Promise<void> {
    await delay(LATENCY_MS);
    if (!Number.isFinite(volume) || volume < 0 || volume > 1) {
      throw new Error("Playback volume must be between 0 and 1");
    }
    this.settings = { ...this.settings, playbackVolume: volume };
    this.voiceVolume = volume;
  }

  async updateTTSVoice(voice: string): Promise<void> {
    await delay(LATENCY_MS);
    const trimmed = voice.trim();
    if ([...trimmed].length > MAX_TTS_VOICE_LENGTH) {
      throw new Error(`TTS voice must be at most ${MAX_TTS_VOICE_LENGTH} characters`);
    }
    this.settings = { ...this.settings, ttsVoice: trimmed };
  }

  async updateBargeIn(enabled: boolean): Promise<void> {
    await delay(LATENCY_MS);
    this.settings = { ...this.settings, bargeIn: enabled };
  }

  async enableMic(conversationID: string): Promise<void> {
    await delay(VOICE_LATENCY_MS);
    if (!conversationID) {
      throw new Error("conversation ID is required");
    }
    if (!this.conversations.has(conversationID)) {
      throw new Error(`conversation not found: ${conversationID}`);
    }

    if (this.micEnabled) {
      if (this.voiceConversationId === conversationID) {
        return;
      }
      this.voiceConversationId = conversationID;
      if (this.voiceState === "thinking" || this.voiceState === "speaking") {
        this.emitVoiceState();
        return;
      }
      this.voiceCycle += 1;
      this.updateVoiceState("listening");
      void this.runVoiceCycle(this.voiceCycle);
      return;
    }

    this.micEnabled = true;
    this.voiceSessionId ??= this.nextId("vs");
    this.voiceConversationId = conversationID;
    if (this.voiceState === "thinking" || this.voiceState === "speaking") {
      this.emitVoiceState();
      return;
    }
    this.voiceCycle += 1;
    this.updateVoiceState("listening");
    void this.runVoiceCycle(this.voiceCycle);
  }

  async disableMic(): Promise<void> {
    await delay(VOICE_LATENCY_MS);
    if (!this.micEnabled) {
      return;
    }
    this.micEnabled = false;
    if (
      this.voiceState === "listening" ||
      this.voiceState === "capturing" ||
      this.voiceState === "transcribing"
    ) {
      this.voiceCycle += 1;
      this.updateVoiceState("idle");
      return;
    }
    // thinking/speaking: the reply keeps running and the state reaches idle at the end.
    this.emitVoiceState();
  }

  async getVoiceStatus(): Promise<VoiceStatus> {
    await delay(VOICE_LATENCY_MS);
    return {
      state: this.voiceState,
      available: true,
      micEnabled: this.micEnabled,
      volume: this.voiceVolume,
    };
  }

  async setVoiceVolume(volume: number): Promise<void> {
    if (!Number.isFinite(volume) || volume < 0 || volume > 1) {
      throw new Error("Playback volume must be between 0 and 1");
    }
    await delay(0);
    this.voiceVolume = volume;
  }

  onReplyEvent(handler: (event: ReplyEventDTO) => void): () => void {
    this.replyListeners.add(handler);
    return () => {
      this.replyListeners.delete(handler);
    };
  }

  onConversationCreated(handler: (event: ConversationCreatedEvent) => void): () => void {
    this.createdListeners.add(handler);
    return () => {
      this.createdListeners.delete(handler);
    };
  }

  onVoiceState(handler: (event: VoiceStateEvent) => void): () => void {
    this.voiceStateListeners.add(handler);
    return () => {
      this.voiceStateListeners.delete(handler);
    };
  }

  onVoiceTranscript(handler: (event: VoiceTranscriptEvent) => void): () => void {
    this.voiceTranscriptListeners.add(handler);
    return () => {
      this.voiceTranscriptListeners.delete(handler);
    };
  }

  onVoiceInterruption(handler: (event: VoiceInterruptionEvent) => void): () => void {
    this.voiceInterruptionListeners.add(handler);
    return () => {
      this.voiceInterruptionListeners.delete(handler);
    };
  }

  private async runVoiceCycle(cycleID: number): Promise<void> {
    const stillRunning = async (ms: number, requireMic: boolean): Promise<boolean> => {
      await delay(ms);
      if (cycleID !== this.voiceCycle) {
        return false;
      }
      return requireMic ? this.micEnabled : true;
    };

    if (!(await stillRunning(VOICE_LISTEN_MS, true))) {
      return;
    }
    this.updateVoiceState("capturing");
    if (!(await stillRunning(VOICE_CAPTURE_MS, true))) {
      return;
    }
    this.updateVoiceState("transcribing");
    if (!(await stillRunning(VOICE_TRANSCRIBE_MS, true))) {
      return;
    }
    if (this.voiceConversationId) {
      this.startVoiceTurn(this.voiceConversationId);
    }
    this.updateVoiceState("thinking");
    if (!(await stillRunning(VOICE_THINK_MS, false))) {
      return;
    }
    this.updateVoiceState("speaking");
    if (this.settings.bargeIn && this.micEnabled) {
      // Headphones-first barge-in demo: arbitrating → continue decision.
      if (!(await stillRunning(600, false))) {
        return;
      }
      this.updateVoiceState("arbitrating");
      if (!(await stillRunning(700, false))) {
        return;
      }
      if (this.voiceConversationId && this.voiceSessionId) {
        this.emitVoiceInterruption({
          sessionId: this.voiceSessionId,
          conversationId: this.voiceConversationId,
          decision: "continue",
          transcript: "Wait, tell me more",
          emotion: "curious",
          style: "brief",
        });
      }
      this.updateVoiceState("speaking");
      if (!(await stillRunning(700, false))) {
        return;
      }
    } else if (!(await stillRunning(VOICE_SPEAK_MS, false))) {
      return;
    }
    if (this.micEnabled && this.voiceConversationId) {
      this.updateVoiceState("listening");
      void this.runVoiceCycle(cycleID);
    } else {
      this.updateVoiceState("idle");
    }
  }

  /** Simulated voice turn: transcript event + the normal mock reply stream. */
  private startVoiceTurn(conversationID: string): void {
    const conversation = this.conversations.get(conversationID);
    if (!conversation || this.generations.has(conversationID)) {
      return;
    }
    const text = DEMO_VOICE_PHRASES[this.seq % DEMO_VOICE_PHRASES.length];
    const timestamp = now();
    const userMessage: Message = {
      id: this.nextId("msg"),
      role: "user",
      content: text,
      status: "completed",
      createdAt: timestamp,
      updatedAt: timestamp,
    };
    const assistantMessage: Message = {
      id: this.nextId("msg"),
      role: "assistant",
      content: "",
      status: "pending",
      createdAt: timestamp,
      updatedAt: timestamp,
    };
    conversation.messages.push(userMessage, assistantMessage);
    conversation.updatedAt = timestamp;

    this.emitVoiceTranscript({ conversationId: conversationID, text });
    this.startStreaming(conversation, assistantMessage.id, text);
  }

  private cancel(conversationID: string): void {
    const generation = this.generations.get(conversationID);
    if (!generation) {
      return;
    }
    generation.cancelled = true;
    if (generation.timer) {
      clearTimeout(generation.timer);
    }
    this.generations.delete(conversationID);

    const conversation = this.conversations.get(conversationID);
    const pending = conversation?.messages.find(
      (message) =>
        message.role === "assistant" &&
        (message.status === "pending" || message.status === "streaming"),
    );
    if (conversation && pending) {
      pending.status = "cancelled";
      pending.updatedAt = now();
      conversation.updatedAt = now();
      this.emit({
        kind: "cancelled",
        conversationId: conversationID,
        messageId: pending.id,
      });
    }
  }

  private startStreaming(conversation: Conversation, messageID: string, userText: string): void {
    const trimmed = userText.trim();
    const fails = trimmed.startsWith("/fail");
    const slow = trimmed.startsWith("/slow");
    const createsConversation = trimmed.startsWith("/new");
    const body = trimmed.replace(/^\/(fail|slow|new)\s*/, "");

    const reply = fails
      ? ""
      : createsConversation
        ? `Started a new conversation: "${body || "New conversation"}".\n\n${CANNED_REPLIES[this.seq % CANNED_REPLIES.length]}`
        : `You wrote: "${body || "…"}".\n\n${CANNED_REPLIES[this.seq % CANNED_REPLIES.length]}`;

    const generation: Generation = { cancelled: false, timer: null };
    this.generations.set(conversation.id, generation);

    const assistant = conversation.messages.find((message) => message.id === messageID);
    if (!assistant) {
      this.generations.delete(conversation.id);
      return;
    }

    const chunks = reply.match(/[\s\S]{1,7}/g) ?? [];
    let index = 0;

    const tick = (): void => {
      if (generation.cancelled) {
        return;
      }
      if (fails && index === 0) {
        generation.timer = setTimeout(() => {
          this.generations.delete(conversation.id);
          assistant.status = "failed";
          assistant.updatedAt = now();
          conversation.updatedAt = now();
          this.emit({
            kind: "failed",
            conversationId: conversation.id,
            messageId: messageID,
            error: "Provider unavailable (demo error from the /fail trigger)",
          });
        }, 400);
        return;
      }
      if (index >= chunks.length) {
        generation.timer = setTimeout(() => {
          this.generations.delete(conversation.id);
          assistant.status = "completed";
          assistant.updatedAt = now();
          conversation.updatedAt = now();
          this.emit({
            kind: "done",
            conversationId: conversation.id,
            messageId: messageID,
            text: reply,
          });
        }, 120);
        return;
      }

      const delta = chunks[index];
      index += 1;
      assistant.status = "streaming";
      assistant.content += delta;
      assistant.updatedAt = now();
      this.emit({
        kind: "delta",
        conversationId: conversation.id,
        messageId: messageID,
        delta,
      });
      generation.timer = setTimeout(tick, slow ? 220 : 65);
    };

    generation.timer = setTimeout(tick, slow ? 600 : 250);
  }
}

export const mockBackend: Backend = new MockBackend();
