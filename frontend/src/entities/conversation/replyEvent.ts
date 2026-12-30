import type {
  ContextOccupancy,
  Message,
  MessageStats,
  MessageToolCall,
  ReplyEventDTO,
} from "../../shared/api/backend";
import { applyActivityUpdate } from "./messageActivity.ts";

export function emptyMessageFields(): Pick<Message, "reasoning" | "toolCalls"> {
  return { reasoning: "", toolCalls: [] };
}

// Mirrors the backend rule: a failed or cancelled reply settles tool calls
// left running (no per-call event is emitted on terminal transitions).
export function settleRunningToolCalls(
  toolCalls: MessageToolCall[],
  status: "failed" | "cancelled",
): MessageToolCall[] {
  if (!toolCalls.some((call) => call.status === "running")) {
    return toolCalls;
  }
  return toolCalls.map((call) =>
    call.status === "running"
      ? { ...call, status, ...(status === "failed" ? { isError: true } : {}) }
      : call,
  );
}

export function contextAfterTerminal(
  current: ContextOccupancy | null,
  stats: MessageStats | null | undefined,
): ContextOccupancy | null {
  if (!stats) {
    return current;
  }
  if (stats.contextTokens == null) {
    return null;
  }
  return { usedTokens: stats.contextTokens, windowTokens: stats.contextWindow };
}

function upsertToolCall(
  toolCalls: MessageToolCall[],
  call: MessageToolCall,
): MessageToolCall[] {
  if (!toolCalls.some((entry) => entry.id === call.id)) {
    return [...toolCalls, call];
  }
  return toolCalls.map((entry) => (entry.id === call.id ? call : entry));
}

function createAssistantMessage(id: string, timestamp: string): Message {
  return {
    id,
    role: "assistant",
    content: "",
    ...emptyMessageFields(),
    status: "streaming",
    createdAt: timestamp,
    updatedAt: timestamp,
    stats: null,
  };
}

export function ensureAssistantMessage(
  messages: Message[],
  messageId: string,
  timestamp: string,
): Message[] {
  return messages.some((message) => message.id === messageId)
    ? messages
    : [...messages, createAssistantMessage(messageId, timestamp)];
}

export function applyReplyEventToMessage(
  message: Message,
  event: ReplyEventDTO,
  timestamp: string,
): Message {
  if (event.messageId !== message.id) {
    return message;
  }
  switch (event.kind) {
    case "started":
      return message;
    case "delta":
      return {
        ...message,
        content: message.content + event.delta,
        status: "streaming",
        updatedAt: timestamp,
      };
    case "reasoning":
      return {
        ...message,
        reasoning: message.reasoning + event.delta,
        status: "streaming",
        updatedAt: timestamp,
      };
    case "tool":
      return {
        ...message,
        toolCalls: upsertToolCall(message.toolCalls, event.call),
        status: "streaming",
        updatedAt: timestamp,
      };
    case "activity": {
      const entries = event.entries ?? [];
      const rounds = event.rounds ?? [];
      if (entries.length === 0 && rounds.length === 0) {
        return message;
      }
      const settled =
        message.status === "completed" ||
        message.status === "failed" ||
        message.status === "cancelled";
      return {
        ...message,
        activity: applyActivityUpdate(message.activity, entries, rounds),
        status: settled ? message.status : "streaming",
        updatedAt: settled ? message.updatedAt : timestamp,
      };
    }
    case "done":
      return {
        ...message,
        content: event.text,
        status: "completed",
        stats: event.stats ?? message.stats ?? null,
      };
    case "failed":
      return {
        ...message,
        toolCalls: settleRunningToolCalls(message.toolCalls, "failed"),
        status: "failed",
        stats: event.stats ?? message.stats ?? null,
      };
    case "cancelled":
      return {
        ...message,
        toolCalls: settleRunningToolCalls(message.toolCalls, "cancelled"),
        status: "cancelled",
        stats: event.stats ?? message.stats ?? null,
      };
  }
}

export function applyReplyEventToMessages(
  messages: Message[],
  event: ReplyEventDTO,
  timestamp: string,
): Message[] {
  if (!event.messageId) {
    return messages;
  }
  return ensureAssistantMessage(messages, event.messageId, timestamp).map(
    (message) => applyReplyEventToMessage(message, event, timestamp),
  );
}
