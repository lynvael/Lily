// In-memory мок бэкенда для разработки в браузере без Go (VITE_BACKEND=mock
// либо bindings не сгенерированы). Данные не персистятся.
// Контракт зеркалит реальные bindings (см. lib/backend.ts).
//
// Демо-триггеры в тексте сообщения:
//   "/fail ..." — ответ завершится ошибкой (проверка UI ошибок);
//   "/slow ..." — медленный стрим (проверка индикатора и отмены).

import type {
  Backend,
  Conversation,
  ConversationSummary,
  GenerationParams,
  Message,
  ReplyEventDTO,
  Settings,
  UpdateDefaultModelArgs,
} from "./backend";

const LATENCY_MS = 180;

const CANNED_REPLIES = [
  "Привет! Я Lily — текстовый и голосовой ассистент.\n\nСейчас фронтенд работает на мок-бэкенде: ответ сгенерирован локально, чтобы проверить интерфейс. Как только будут готовы bindings и Go-сервисы, подключение переключится автоматически.",
  "Приняла сообщение. Это демо-ответ: настоящего вызова LLM здесь нет.\n\nСледующий этап — голосовые контролы и подключение реальных провайдеров через SettingsService.",
  "Хороший вопрос! В мок-режиме я отвечаю заготовленным текстом, но стриминг, отмена генерации и статусы сообщений работают по-настоящему — события эмитит этот же мок.",
];

/** Зеркалит conversation/domain.DefaultGenerationParams(). */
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
    systemPrompt: "Ты — Lily, доброжелательный ассистент. Отвечай кратко и по делу.",
    params: structuredClone(DEFAULT_PARAMS),
  },
  sttProfile: "",
  ttsProfile: "",
  llmProfiles: [
    {
      id: "llm-openai-gpt-4o-mini",
      model: "gpt-4o-mini",
      endpoint: "https://api.openai.com/v1",
    },
    { id: "llm-openai-gpt-4o", model: "gpt-4o", endpoint: "https://api.openai.com/v1" },
    { id: "llm-ollama-llama", model: "llama3.1", endpoint: "http://localhost:11434/v1" },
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
  private listeners = new Set<(event: ReplyEventDTO) => void>();
  private generations = new Map<string, Generation>();
  private settings: Settings = structuredClone(DEFAULT_SETTINGS);
  private seq = 0;

  constructor() {
    this.seed();
  }

  private seed(): void {
    const timestamp = now();
    const conversation: Conversation = {
      id: this.nextId("conv"),
      title: "Первый диалог",
      createdAt: timestamp,
      updatedAt: timestamp,
      messages: [
        {
          id: this.nextId("msg"),
          role: "user",
          content: "Привет, Lily!",
          status: "completed",
          createdAt: timestamp,
          updatedAt: timestamp,
        },
        {
          id: this.nextId("msg"),
          role: "assistant",
          content:
            "Здравствуй! Я Lily. Это демо-диалог на мок-бэкенде — можно писать сообщения, создавать и удалять диалоги, пробовать отмену генерации.",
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
    for (const listener of this.listeners) {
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
      title: title.trim() || "Новый диалог",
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
      throw new Error(`диалог не найден: ${id}`);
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
      throw new Error(`диалог не найден: ${conversationID}`);
    }
    if (this.generations.has(conversationID)) {
      throw new Error("в диалоге уже идёт генерация");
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
    // null/отсутствует → дефолт бэкенда; явное значение (включая 0) сохраняется.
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

  onReplyEvent(handler: (event: ReplyEventDTO) => void): () => void {
    this.listeners.add(handler);
    return () => {
      this.listeners.delete(handler);
    };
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
    const body = trimmed.replace(/^\/(fail|slow)\s*/, "");

    const reply = fails
      ? ""
      : `Ты написал: «${body || "…"}».\n\n${CANNED_REPLIES[this.seq % CANNED_REPLIES.length]}`;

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
            error: "Провайдер недоступен (демо-ошибка по триггеру /fail)",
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
