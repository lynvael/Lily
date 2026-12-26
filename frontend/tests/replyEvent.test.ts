import { test } from "node:test";
import assert from "node:assert/strict";
import type {
  Message,
  MessageStats,
  MessageToolCall,
  ReplyEventDTO,
} from "../src/lib/backend.ts";
import {
  applyReplyEventToMessage,
  applyReplyEventToMessages,
  contextAfterTerminal,
  emptyMessageFields,
  ensureAssistantMessage,
  settleRunningToolCalls,
} from "../src/stores/replyEvent.ts";

const CREATED = "2026-12-26T10:00:00.000Z";
const UPDATED = "2026-12-26T10:00:05.000Z";

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: "assistant-1",
    role: "assistant",
    content: "",
    reasoning: "",
    toolCalls: [],
    status: "streaming",
    createdAt: CREATED,
    updatedAt: CREATED,
    stats: null,
    ...overrides,
  };
}

function makeUserMessage(): Message {
  return {
    id: "user-1",
    role: "user",
    content: "hello",
    reasoning: "",
    toolCalls: [],
    status: "completed",
    createdAt: CREATED,
    updatedAt: CREATED,
    stats: null,
  };
}

function makeStats(overrides: Partial<MessageStats> = {}): MessageStats {
  return {
    model: "test-model",
    profileId: "profile-1",
    modelMs: 10,
    toolMs: 0,
    decodeMs: 5,
    wallMs: 20,
    contextWindow: 8192,
    steps: [],
    toolCalls: [],
    ...overrides,
  };
}

function makeCall(overrides: Partial<MessageToolCall> = {}): MessageToolCall {
  return {
    id: "call-1",
    name: "create_conversation",
    arguments: "{}",
    status: "running",
    durationMs: 0,
    ...overrides,
  };
}

test("delta creates the assistant message and appends the chunk", () => {
  const user = makeUserMessage();
  const messages = [user];
  const event: ReplyEventDTO = {
    kind: "delta",
    conversationId: "conv-1",
    messageId: "assistant-1",
    delta: "Hel",
  };

  const result = applyReplyEventToMessages(messages, event, UPDATED);

  assert.equal(messages.length, 1, "input list must not be mutated");
  assert.equal(result.length, 2);
  assert.equal(result[0], user);
  assert.deepEqual(result[1], {
    id: "assistant-1",
    role: "assistant",
    content: "Hel",
    reasoning: "",
    toolCalls: [],
    status: "streaming",
    createdAt: UPDATED,
    updatedAt: UPDATED,
    stats: null,
  });
});

test("delta appends existing content and preserves artifacts", () => {
  const call = makeCall();
  const stats = makeStats();
  const original = makeMessage({
    content: "Hel",
    reasoning: "because",
    toolCalls: [call],
    status: "failed",
    updatedAt: CREATED,
    stats,
  });
  const event: ReplyEventDTO = {
    kind: "delta",
    conversationId: "conv-1",
    messageId: "assistant-1",
    delta: "lo",
  };

  const result = applyReplyEventToMessage(original, event, UPDATED);

  assert.equal(result.content, "Hello");
  assert.equal(result.reasoning, "because");
  assert.equal(result.toolCalls, original.toolCalls);
  assert.equal(result.status, "streaming");
  assert.equal(result.createdAt, CREATED);
  assert.equal(result.updatedAt, UPDATED);
  assert.equal(result.stats, stats);
  assert.equal(original.content, "Hel");
  assert.equal(original.status, "failed");
  assert.equal(original.updatedAt, CREATED);
});

test("reasoning appends to reasoning only and streams", () => {
  const original = makeMessage({
    content: "answer",
    reasoning: "step 1",
    updatedAt: CREATED,
  });
  const event: ReplyEventDTO = {
    kind: "reasoning",
    conversationId: "conv-1",
    messageId: "assistant-1",
    delta: " and step 2",
  };

  const result = applyReplyEventToMessage(original, event, UPDATED);

  assert.equal(result.content, "answer");
  assert.equal(result.reasoning, "step 1 and step 2");
  assert.equal(result.status, "streaming");
  assert.equal(result.updatedAt, UPDATED);
  assert.equal(original.reasoning, "step 1");
  assert.equal(original.updatedAt, CREATED);
});

test("tool appends a new call and replaces a known call by id", () => {
  const original = makeMessage({ updatedAt: CREATED });
  const runningCall = makeCall({ status: "completed", result: "{}", durationMs: 12 });
  const appendEvent: ReplyEventDTO = {
    kind: "tool",
    conversationId: "conv-1",
    messageId: "assistant-1",
    call: runningCall,
  };

  const appended = applyReplyEventToMessage(original, appendEvent, UPDATED);
  assert.deepEqual(appended.toolCalls, [runningCall]);
  assert.equal(appended.toolCalls[0], runningCall);
  assert.equal(appended.status, "streaming");
  assert.equal(appended.updatedAt, UPDATED);
  assert.deepEqual(original.toolCalls, []);

  const otherCall = makeCall({ id: "call-2", name: "other" });
  const withTwo = makeMessage({ toolCalls: [makeCall(), otherCall] });
  const finalCall = makeCall({ status: "completed", result: "done", durationMs: 40 });
  const replaceEvent: ReplyEventDTO = {
    kind: "tool",
    conversationId: "conv-1",
    messageId: "assistant-1",
    call: finalCall,
  };

  const replaced = applyReplyEventToMessage(withTwo, replaceEvent, UPDATED);
  assert.equal(replaced.toolCalls.length, 2);
  assert.equal(replaced.toolCalls[0], finalCall);
  assert.equal(replaced.toolCalls[1], otherCall);
  assert.equal(withTwo.toolCalls[0].status, "running");
});

test("done sets final text, completes and keeps updatedAt", () => {
  const oldStats = makeStats({ model: "old" });
  const newStats = makeStats({ model: "new" });
  const call = makeCall();
  const original = makeMessage({
    content: "partial",
    reasoning: "why",
    toolCalls: [call],
    updatedAt: CREATED,
    stats: oldStats,
  });
  const event: ReplyEventDTO = {
    kind: "done",
    conversationId: "conv-1",
    messageId: "assistant-1",
    text: "final",
    stats: newStats,
  };

  const result = applyReplyEventToMessage(original, event, UPDATED);

  assert.equal(result.content, "final");
  assert.equal(result.status, "completed");
  assert.equal(result.stats, newStats);
  assert.equal(result.reasoning, "why");
  assert.equal(result.toolCalls, original.toolCalls);
  assert.equal(result.updatedAt, CREATED);
});

test("terminal events keep existing stats when the event carries none", () => {
  const oldStats = makeStats();
  const events: ReplyEventDTO[] = [
    { kind: "done", conversationId: "conv-1", messageId: "assistant-1", text: "x" },
    { kind: "failed", conversationId: "conv-1", messageId: "assistant-1", error: "boom" },
    { kind: "cancelled", conversationId: "conv-1", messageId: "assistant-1" },
  ];

  for (const event of events) {
    const withStats = applyReplyEventToMessage(
      makeMessage({ stats: oldStats }),
      event,
      UPDATED,
    );
    assert.equal(withStats.stats, oldStats, `${event.kind} keeps existing stats`);

    const withoutStats = applyReplyEventToMessage(makeMessage(), event, UPDATED);
    assert.equal(withoutStats.stats, null, `${event.kind} keeps null stats`);
  }
});

test("done creates a completed assistant message when missing", () => {
  const stats = makeStats();
  const event: ReplyEventDTO = {
    kind: "done",
    conversationId: "conv-1",
    messageId: "assistant-1",
    text: "final",
    stats,
  };

  const result = applyReplyEventToMessages([makeUserMessage()], event, UPDATED);

  assert.equal(result.length, 2);
  assert.deepEqual(result[1], {
    id: "assistant-1",
    role: "assistant",
    content: "final",
    reasoning: "",
    toolCalls: [],
    status: "completed",
    createdAt: UPDATED,
    updatedAt: UPDATED,
    stats,
  });
});

test("failed settles running tool calls and flags errors", () => {
  const running = makeCall({ id: "call-running" });
  const completed = makeCall({ id: "call-completed", status: "completed", result: "ok" });
  const cancelled = makeCall({ id: "call-cancelled", status: "cancelled" });
  const original = makeMessage({
    content: "partial",
    toolCalls: [running, completed, cancelled],
    updatedAt: CREATED,
  });
  const event: ReplyEventDTO = {
    kind: "failed",
    conversationId: "conv-1",
    messageId: "assistant-1",
    error: "provider error",
  };

  const result = applyReplyEventToMessage(original, event, UPDATED);

  assert.equal(result.status, "failed");
  assert.equal(result.content, "partial");
  assert.equal(result.updatedAt, CREATED);
  assert.equal(result.toolCalls.length, 3);
  assert.deepEqual(result.toolCalls[0], {
    ...running,
    status: "failed",
    isError: true,
  });
  assert.equal(result.toolCalls[1], completed);
  assert.equal(result.toolCalls[2], cancelled);
  assert.equal(original.toolCalls[0].status, "running");
});

test("cancelled settles running tool calls without isError", () => {
  const running = makeCall({ id: "call-running" });
  const completed = makeCall({ id: "call-completed", status: "completed", result: "ok" });
  const original = makeMessage({
    toolCalls: [running, completed],
    updatedAt: CREATED,
  });
  const event: ReplyEventDTO = {
    kind: "cancelled",
    conversationId: "conv-1",
    messageId: "assistant-1",
  };

  const result = applyReplyEventToMessage(original, event, UPDATED);

  assert.equal(result.status, "cancelled");
  assert.equal(result.updatedAt, CREATED);
  assert.equal(result.toolCalls[0].status, "cancelled");
  assert.equal("isError" in result.toolCalls[0], false);
  assert.equal(result.toolCalls[1], completed);
});

test("settleRunningToolCalls reuses the array when no call is running", () => {
  const calls = [
    makeCall({ id: "a", status: "completed" }),
    makeCall({ id: "b", status: "failed", isError: true }),
    makeCall({ id: "c", status: "cancelled" }),
  ];

  assert.equal(settleRunningToolCalls(calls, "failed"), calls);
  assert.equal(settleRunningToolCalls(calls, "cancelled"), calls);
});

test("applyReplyEventToMessage ignores messages with a different id", () => {
  const message = makeMessage({ id: "other" });
  const event: ReplyEventDTO = {
    kind: "delta",
    conversationId: "conv-1",
    messageId: "assistant-1",
    delta: "chunk",
  };

  assert.equal(applyReplyEventToMessage(message, event, UPDATED), message);
});

test("empty messageId leaves the thread untouched", () => {
  const messages = [makeUserMessage()];
  const event: ReplyEventDTO = {
    kind: "failed",
    conversationId: "conv-1",
    messageId: "",
    error: "stream failed",
  };

  assert.equal(applyReplyEventToMessages(messages, event, UPDATED), messages);
});

test("ensureAssistantMessage appends only when the id is missing", () => {
  const existing = makeMessage();
  const messages = [existing];

  assert.equal(ensureAssistantMessage(messages, "assistant-1", UPDATED), messages);

  const extended = ensureAssistantMessage(messages, "assistant-2", UPDATED);
  assert.equal(extended.length, 2);
  assert.equal(extended[0], existing);
  assert.equal(extended[1].id, "assistant-2");
  assert.equal(extended[1].createdAt, UPDATED);
});

test("contextAfterTerminal maps stats into occupancy", () => {
  const current = { usedTokens: 10, windowTokens: 100 };

  assert.equal(contextAfterTerminal(current, undefined), current);
  assert.equal(contextAfterTerminal(current, null), current);
  assert.deepEqual(
    contextAfterTerminal(
      current,
      makeStats({ contextWindow: 16384, contextTokens: 1234 }),
    ),
    { usedTokens: 1234, windowTokens: 16384 },
  );
  assert.equal(
    contextAfterTerminal(current, makeStats({ contextWindow: 16384 })),
    null,
  );
  assert.equal(
    contextAfterTerminal(
      current,
      { ...makeStats(), contextTokens: null } as unknown as MessageStats,
    ),
    null,
  );
  assert.deepEqual(
    contextAfterTerminal(
      current,
      makeStats({ contextWindow: 8192, contextTokens: 0 }),
    ),
    { usedTokens: 0, windowTokens: 8192 },
  );
});

test("emptyMessageFields returns fresh empty artifacts", () => {
  const first = emptyMessageFields();
  const second = emptyMessageFields();

  assert.deepEqual(first, { reasoning: "", toolCalls: [] });
  assert.notEqual(first, second);
  assert.notEqual(first.toolCalls, second.toolCalls);
});
