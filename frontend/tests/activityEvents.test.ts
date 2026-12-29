import { test } from "node:test";
import assert from "node:assert/strict";
import type {
  Message,
  MessageActivity,
  MessageActivityEntry,
  MessageActivityRound,
  MessageToolCall,
  ReplyEventDTO,
} from "../src/lib/backend.ts";
import {
  applyReplyEventToMessage,
  applyReplyEventToMessages,
} from "../src/stores/replyEvent.ts";
import { mergeLiveMessage, mergeSnapshotMessages } from "../src/stores/chatMove.ts";
import { applyReplyEventToGenerating } from "../src/stores/backgroundGeneration.ts";
import { buildMessageActivityView } from "../src/features/chat/activityView.ts";

const CREATED = "2026-12-30T10:00:00.000Z";
const UPDATED = "2026-12-30T10:00:01.000Z";

function message(overrides: Partial<Message> = {}): Message {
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

function activityEvent(
  entries: MessageActivityEntry[],
  rounds: MessageActivityRound[] = [],
  overrides: Partial<Extract<ReplyEventDTO, { kind: "activity" }>> = {},
): ReplyEventDTO {
  return {
    kind: "activity",
    conversationId: "conv-1",
    messageId: "assistant-1",
    entries,
    rounds,
    ...overrides,
  };
}

function entry(
  id: string,
  kind: string,
  overrides: Partial<MessageActivityEntry> = {},
): MessageActivityEntry {
  return { id, kind, round: 1, placement: "round", ...overrides };
}

test("activity event creates the assistant message and upserts entries without duplicates", () => {
  const messages: Message[] = [];
  const first = applyReplyEventToMessages(
    messages,
    activityEvent(
      [entry("seg_1", "commentary", { range: { source: "text", start: 0, end: 3 } })],
      [{ number: 1, boundary: "open" }],
    ),
    UPDATED,
  );
  assert.equal(first.length, 1);
  assert.equal(first[0].status, "streaming");
  assert.equal(first[0].activity?.version, 1);
  assert.deepEqual(first[0].activity?.entries.map((item) => item.id), ["seg_1"]);

  const second = applyReplyEventToMessages(
    first,
    activityEvent(
      [
        entry("seg_1", "commentary", { range: { source: "text", start: 0, end: 6 } }),
        entry("seg_2", "reasoning", {
          range: { source: "reasoning", start: 0, end: 2 },
        }),
      ],
      [{ number: 1, boundary: "open" }],
    ),
    UPDATED,
  );
  assert.deepEqual(second[0].activity?.entries.map((item) => item.id), ["seg_1", "seg_2"]);
  assert.deepEqual(second[0].activity?.entries[0].range, {
    source: "text",
    start: 0,
    end: 6,
  });
  assert.equal(second[0].activity?.rounds.length, 1);
});

test("duplicate activity events are idempotent and keep stable order", () => {
  const event = activityEvent(
    [entry("a", "commentary"), entry("b", "commentary")],
    [{ number: 1, boundary: "open" }],
  );
  const once = applyReplyEventToMessages([message()], event, UPDATED);
  const twice = applyReplyEventToMessages(once, event, UPDATED);
  assert.deepEqual(twice[0].activity, once[0].activity);
  assert.deepEqual(twice[0].activity?.entries.map((item) => item.id), ["a", "b"]);
});

test("late activity updates a settled reply without reopening it", () => {
  const settled = message({
    status: "completed",
    content: "final",
    activity: {
      version: 1,
      entries: [entry("seg_1", "commentary", { range: { source: "text", start: 0, end: 5 } })],
      rounds: [{ number: 1, boundary: "open" }],
    },
  });
  const next = applyReplyEventToMessage(
    settled,
    activityEvent(
      [entry("seg_1", "final", { range: { source: "text", start: 0, end: 5 } })],
      [{ number: 1, boundary: "completed" }],
    ),
    UPDATED,
  );
  assert.equal(next.status, "completed");
  assert.equal(next.activity?.entries[0].kind, "final");
  assert.equal(next.activity?.rounds[0].boundary, "completed");
  assert.equal(next.updatedAt, CREATED);

  const failed = applyReplyEventToMessage(
    message({ status: "failed" }),
    activityEvent([entry("seg_1", "commentary")], [{ number: 1, boundary: "failed" }]),
    UPDATED,
  );
  assert.equal(failed.status, "failed");
  const cancelled = applyReplyEventToMessage(
    message({ status: "cancelled" }),
    activityEvent([entry("seg_1", "commentary")], [{ number: 1, boundary: "cancelled" }]),
    UPDATED,
  );
  assert.equal(cancelled.status, "cancelled");
});

test("terminal events preserve activity and an activity event with no data is a no-op", () => {
  const withActivity = message({
    activity: {
      version: 1,
      entries: [entry("seg_1", "commentary")],
      rounds: [{ number: 1, boundary: "open" }],
    },
  });
  const done = applyReplyEventToMessage(
    withActivity,
    { kind: "done", conversationId: "conv-1", messageId: "assistant-1", text: "final" },
    UPDATED,
  );
  assert.equal(done.content, "final");
  assert.equal(done.status, "completed");
  assert.deepEqual(done.activity, withActivity.activity);

  const empty = applyReplyEventToMessage(
    withActivity,
    activityEvent([], []),
    UPDATED,
  );
  assert.equal(empty, withActivity);
});

test("voice-style activity before delta resolves to the final bubble once text arrives", () => {
  let current = applyReplyEventToMessages(
    [message({ id: "voice-1", status: "streaming" })],
    activityEvent(
      [entry("seg_1", "commentary", { range: { source: "text", start: 0, end: 3 } })],
      [{ number: 1, boundary: "open" }],
      { messageId: "voice-1" },
    ),
    UPDATED,
  );
  assert.equal(buildMessageActivityView(current[0]).displayText, "");
  current = applyReplyEventToMessages(
    current,
    {
      kind: "delta",
      conversationId: "conv-1",
      messageId: "voice-1",
      delta: "Hi.",
    },
    UPDATED,
  );
  assert.equal(buildMessageActivityView(current[0]).displayText, "Hi.");
  current = applyReplyEventToMessages(
    current,
    activityEvent(
      [entry("seg_1", "final", { range: { source: "text", start: 0, end: 3 } })],
      [{ number: 1, boundary: "completed" }],
      { messageId: "voice-1" },
    ),
    UPDATED,
  );
  current = applyReplyEventToMessages(
    current,
    {
      kind: "done",
      conversationId: "conv-1",
      messageId: "voice-1",
      text: "Hi.",
    },
    UPDATED,
  );
  assert.equal(current[0].status, "completed");
  assert.equal(buildMessageActivityView(current[0]).displayText, "Hi.");
  assert.equal(buildMessageActivityView(current[0]).activityVisible, false);
});

test("reconcile merges live activity without duplicating entries and honors terminals", () => {
  const snapshot = message({
    content: "check final",
    status: "streaming",
    activity: {
      version: 1,
      entries: [
        entry("seg_1", "commentary", { range: { source: "text", start: 0, end: 5 } }),
        entry("call_1", "action", { kind: "action", placement: "tool_boundary" }),
      ],
      rounds: [{ number: 1, boundary: "tool_calls" }, { number: 2, boundary: "open" }],
    },
  });
  const live = message({
    content: "check final",
    status: "streaming",
    activity: {
      version: 1,
      entries: [
        entry("seg_1", "commentary", { range: { source: "text", start: 0, end: 5 } }),
        entry("call_1", "action", { kind: "action", placement: "tool_boundary" }),
        entry("seg_2", "commentary", { range: { source: "text", start: 5, end: 11 } }),
      ],
      rounds: [{ number: 1, boundary: "tool_calls" }, { number: 2, boundary: "open" }],
    },
    updatedAt: UPDATED,
  });
  const merged = mergeLiveMessage(snapshot, live, true);
  assert.deepEqual(merged.activity?.entries.map((item) => item.id), [
    "seg_1",
    "call_1",
    "seg_2",
  ]);
  assert.equal(merged.content, "check final");

  const settledSnapshot = message({
    status: "completed",
    content: "final",
    activity: {
      version: 1,
      entries: [entry("seg_1", "final", { range: { source: "text", start: 0, end: 5 } })],
      rounds: [{ number: 1, boundary: "completed" }],
    },
  });
  const olderLive = message({
    status: "streaming",
    content: "fin",
    activity: {
      version: 1,
      entries: [entry("seg_1", "commentary", { range: { source: "text", start: 0, end: 3 } })],
      rounds: [{ number: 1, boundary: "open" }],
    },
  });
  const authoritative = mergeLiveMessage(settledSnapshot, olderLive, true);
  assert.equal(authoritative.status, "completed");
  assert.equal(authoritative.activity?.entries[0].kind, "final");

  const snapshotMessages = mergeSnapshotMessages(
    [snapshot],
    [live],
    () => true,
  );
  assert.equal(snapshotMessages.length, 1);
  assert.equal(snapshotMessages[0].activity?.entries.length, 3);
});

test("live-only snapshot messages survive reconcile with activity intact", () => {
  const snapshot: Message = message({ id: "other", role: "user", content: "older" });
  const live = message({
    id: "assistant-live",
    activity: {
      version: 1,
      entries: [entry("seg_1", "commentary")],
      rounds: [{ number: 1, boundary: "open" }],
    },
  });
  const result = mergeSnapshotMessages([snapshot], [live], () => true);
  assert.deepEqual(result.map((item) => item.id), ["other", "assistant-live"]);
  assert.equal(result[1].activity?.entries[0].id, "seg_1");
});

test("background generation treats activity as non-terminal and matches message ids", () => {
  const ids = ["conv-1"];
  assert.deepEqual(applyReplyEventToGenerating([], activityEvent([entry("a", "commentary")])), [
    "conv-1",
  ]);
  assert.deepEqual(
    applyReplyEventToGenerating(ids, activityEvent([], [], { messageId: "" })),
    ids,
  );
  assert.deepEqual(
    applyReplyEventToGenerating(ids, {
      kind: "done",
      conversationId: "conv-1",
      messageId: "assistant-1",
      text: "",
    }),
    [],
  );
});

test("tool snapshots and activity entries update action status and timing together", () => {
  const call: MessageToolCall = {
    id: "call_1",
    name: "create_conversation",
    arguments: '{"title":"Notes"}',
    status: "running",
    durationMs: 0,
  };
  let current = applyReplyEventToMessage(
    message({ id: "assistant-1" }),
    activityEvent(
      [
        {
          id: "call_1",
          kind: "action",
          round: 1,
          placement: "tool_boundary",
          metadata: { label: "Create conversation", group: "conversation" },
        },
      ],
      [{ number: 1, boundary: "tool_calls" }],
    ),
    UPDATED,
  );
  current = applyReplyEventToMessage(
    current,
    { kind: "tool", conversationId: "conv-1", messageId: "assistant-1", call },
    UPDATED,
  );
  let view = buildMessageActivityView(current);
  assert.equal(view.model.rows[0].label, "create_conversation");
  assert.equal(view.model.rows[0].statusLabel, "Running");
  assert.equal(view.model.summary[0].text, "Running create_conversation");

  current = applyReplyEventToMessage(
    current,
    {
      kind: "tool",
      conversationId: "conv-1",
      messageId: "assistant-1",
      call: {
        ...call,
        status: "completed",
        result: '{"conversationId":"conv_2"}',
        durationMs: 42,
      },
    },
    UPDATED,
  );
  current = applyReplyEventToMessage(
    current,
    activityEvent(
      [
        {
          id: "call_1",
          kind: "action",
          round: 1,
          placement: "tool_boundary",
          timing: { startedAt: CREATED, endedAt: UPDATED, durationMs: 42 },
          metadata: { label: "Create conversation", group: "conversation" },
        },
      ],
      [
        { number: 1, boundary: "tool_calls" },
        { number: 2, boundary: "completed" },
      ],
    ),
    UPDATED,
  );
  view = buildMessageActivityView(current);
  assert.equal(view.model.rows[0].statusLabel, "Completed");
  assert.equal(view.model.rows[0].durationText, "42 ms");
  assert.equal(view.model.rows[0].members[0].result, '{"conversationId":"conv_2"}');
  assert.equal(view.model.summaryText, "Created 1 conversation");
});

test("activity message shapes with unsupported versions are preserved through merge", () => {
  const snapshot = message({
    status: "completed",
    content: "kept",
    activity: {
      version: 2,
      entries: [{ id: "generic", kind: "generic", round: 0, placement: "unknown" }],
      rounds: [],
    } satisfies MessageActivity,
  });
  const live = message({ status: "completed", content: "kept" });
  const merged = mergeLiveMessage(snapshot, live, false);
  assert.equal(merged.activity?.version, 2);
  assert.equal(buildMessageActivityView(merged).displayText, "kept");
});
