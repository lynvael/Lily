import { test } from "node:test";
import assert from "node:assert/strict";
import type {
  Message,
  MessageActivity,
  MessageActivityEntry,
  MessageToolCall,
} from "../src/lib/backend.ts";
import {
  buildMessageActivityView,
  sliceUtf8Bytes,
  utf8ByteLength,
} from "../src/features/chat/activityView.ts";

const CREATED = "2026-12-30T10:00:00.000Z";

function call(overrides: Partial<MessageToolCall> = {}): MessageToolCall {
  return {
    id: "call_1",
    name: "create_conversation",
    arguments: '{"title":"Notes"}',
    result: '{"conversationId":"conv_1"}',
    status: "completed",
    durationMs: 250,
    ...overrides,
  };
}

function message(overrides: Partial<Message> = {}): Message {
  return {
    id: "msg_1",
    role: "assistant",
    content: "",
    reasoning: "",
    toolCalls: [],
    status: "completed",
    createdAt: CREATED,
    updatedAt: CREATED,
    stats: null,
    ...overrides,
  };
}

function activity(
  entries: MessageActivityEntry[],
  rounds: MessageActivity["rounds"] = [],
  version = 1,
): MessageActivity {
  return { version, entries, rounds };
}

function rangeEntry(
  overrides: Partial<MessageActivityEntry> &
    Pick<MessageActivityEntry, "id" | "kind" | "round">,
): MessageActivityEntry {
  return { placement: "round", ...overrides };
}

test("final-only activity adds no summary line and copies only final text", () => {
  const view = buildMessageActivityView(
    message({
      content: "Hello there",
      activity: activity(
        [
          rangeEntry({
            id: "seg_1",
            kind: "final",
            round: 1,
            range: { source: "text", start: 0, end: 11 },
          }),
        ],
        [{ number: 1, boundary: "completed" }],
      ),
    }),
  );
  assert.equal(view.activityVisible, false);
  assert.equal(view.displayText, "Hello there");
  assert.equal(view.model.visible, false);
  assert.deepEqual(view.model.rows, []);
});

test("multi-round commentary and actions stay out of the bubble and Copy target", () => {
  const view = buildMessageActivityView(
    message({
      content: "checking answer",
      reasoning: "why",
      toolCalls: [call()],
      activity: activity(
        [
          rangeEntry({
            id: "seg_1",
            kind: "reasoning",
            round: 1,
            range: { source: "reasoning", start: 0, end: 3 },
            timing: { startedAt: CREATED, endedAt: CREATED, durationMs: 120 },
          }),
          rangeEntry({
            id: "seg_2",
            kind: "commentary",
            round: 1,
            range: { source: "text", start: 0, end: 9 },
          }),
          {
            id: "call_1",
            kind: "action",
            round: 1,
            placement: "tool_boundary",
            timing: { startedAt: CREATED, endedAt: CREATED, durationMs: 250 },
            metadata: {
              kind: "conversation",
              label: "Create conversation",
              icon: "message-square-plus",
              group: "conversation",
            },
          },
          rangeEntry({
            id: "seg_3",
            kind: "final",
            round: 2,
            range: { source: "text", start: 9, end: 15 },
          }),
        ],
        [
          { number: 1, boundary: "tool_calls" },
          { number: 2, boundary: "completed" },
        ],
      ),
    }),
  );

  assert.equal(view.activityVisible, true);
  assert.equal(view.displayText, "answer");
  assert.equal(view.model.counts.reasoning, 1);
  assert.equal(view.model.counts.commentary, 1);
  assert.equal(view.model.counts.actions, 1);
  assert.equal(view.model.summaryText, "Thought for 120 ms · Created 1 conversation");
  assert.deepEqual(
    view.model.rows.map((row) => row.label),
    ["Thought", "Commentary", "create_conversation"],
  );
  assert.equal(view.model.rows[0].preview, null);
  assert.equal(view.model.rows[0].members[0].text, "why");
  assert.equal(view.model.rows[1].preview, "checking");
  const action = view.model.rows[2];
  assert.equal(action.monospace, true);
  assert.equal(action.durationText, "250 ms");
  assert.equal(action.statusLabel, "Completed");
  const member = action.members[0];
  assert.equal(member.arguments, '{"title":"Notes"}');
  assert.equal(member.result, '{"conversationId":"conv_1"}');
  assert.equal(member.truncated, false);
  assert.equal(
    view.model.rows.some((row) => row.preview === "answer"),
    false,
  );
  assert.equal(
    view.model.summary.find((item) => item.key === "reasoning")?.text,
    "Thought for 120 ms",
  );
});

test("live provisional open-round text shows in the bubble until classified at a tool boundary", () => {
  const tokens = "planning answer";
  const tool = call({ status: "running" });
  const base = message({
    status: "streaming",
    content: "Hello ",
    activity: activity(
      [
        rangeEntry({
          id: "seg_1",
          kind: "commentary",
          round: 1,
          range: { source: "text", start: 0, end: 6 },
        }),
      ],
      [{ number: 1, boundary: "open" }],
    ),
  });
  const opening = buildMessageActivityView(base);
  assert.equal(opening.displayText, "Hello ");
  assert.equal(opening.activityVisible, false);
  assert.deepEqual(opening.model.summary, []);
  assert.deepEqual(opening.model.rows, []);

  const boundary = buildMessageActivityView({
    ...base,
    content: `${tokens} `,
    toolCalls: [tool],
    activity: activity(
      [
        rangeEntry({
          id: "seg_1",
          kind: "commentary",
          round: 1,
          range: { source: "text", start: 0, end: 9 },
        }),
        {
          id: "call_1",
          kind: "action",
          round: 1,
          placement: "tool_boundary",
          timing: { startedAt: CREATED },
          metadata: { label: "Create conversation", group: "conversation" },
        },
      ],
      [
        { number: 1, boundary: "tool_calls" },
        { number: 2, boundary: "open" },
      ],
    ),
  });
  assert.equal(boundary.displayText, "");
  assert.equal(boundary.activityVisible, true);
  assert.equal(boundary.model.summary[0].text, "Running create_conversation");
  assert.deepEqual(
    boundary.model.rows.map((row) => row.label),
    ["Commentary", "create_conversation"],
  );
  assert.equal(boundary.model.rows[0].statusLabel, "Completed");
  assert.equal(boundary.model.rows[1].preview, null);
  assert.equal(boundary.model.rows[1].statusLabel, "Running");

  const nextRound = buildMessageActivityView({
    ...base,
    content: `${tokens} `,
    toolCalls: [call({ status: "completed" })],
    activity: activity(
      [
        rangeEntry({
          id: "seg_1",
          kind: "commentary",
          round: 1,
          range: { source: "text", start: 0, end: 9 },
        }),
        {
          id: "call_1",
          kind: "action",
          round: 1,
          placement: "tool_boundary",
          timing: { startedAt: CREATED, durationMs: 10 },
        },
        rangeEntry({
          id: "seg_2",
          kind: "commentary",
          round: 2,
          range: { source: "text", start: 9, end: 15 },
        }),
      ],
      [
        { number: 1, boundary: "tool_calls" },
        { number: 2, boundary: "open" },
      ],
    ),
  });
  assert.equal(nextRound.displayText, "answer");
  assert.equal(nextRound.model.summary[0].text, "Writing…");
  assert.deepEqual(
    nextRound.model.rows.map((row) => row.label),
    ["Commentary", "create_conversation"],
  );
});

test("voice activity arriving before its delta resolves once content arrives", () => {
  const pending = message({
    status: "streaming",
    content: "",
    activity: activity(
      [
        rangeEntry({
          id: "seg_1",
          kind: "commentary",
          round: 1,
          range: { source: "text", start: 0, end: 12 },
        }),
      ],
      [{ number: 1, boundary: "open" }],
    ),
  });
  assert.equal(buildMessageActivityView(pending).displayText, "");
  const withDelta = buildMessageActivityView({ ...pending, content: "Привет" });
  // "Привет" is 12 UTF-8 bytes.
  assert.equal(utf8ByteLength("Привет"), 12);
  assert.equal(withDelta.displayText, "Привет");
  assert.equal(withDelta.activityVisible, false);
  assert.deepEqual(withDelta.model.rows, []);
});

test("final activity arriving before the terminal event is still usable", () => {
  const view = buildMessageActivityView(
    message({
      status: "streaming",
      content: "Hello.",
      activity: activity(
        [
          rangeEntry({
            id: "seg_1",
            kind: "final",
            round: 1,
            range: { source: "text", start: 0, end: 6 },
          }),
        ],
        [{ number: 1, boundary: "completed" }],
      ),
    }),
  );
  assert.equal(view.activityVisible, false);
  assert.equal(view.displayText, "Hello.");
});

test("action-only success has no empty bubble even with preamble commentary", () => {
  const view = buildMessageActivityView(
    message({
      content: "I will check first.",
      toolCalls: [call()],
      activity: activity(
        [
          rangeEntry({
            id: "seg_1",
            kind: "commentary",
            round: 1,
            range: { source: "text", start: 0, end: 19 },
          }),
          {
            id: "call_1",
            kind: "action",
            round: 1,
            placement: "tool_boundary",
            timing: { startedAt: CREATED, durationMs: 12 },
          },
        ],
        [
          { number: 1, boundary: "tool_calls" },
          { number: 2, boundary: "completed" },
        ],
      ),
    }),
  );
  assert.equal(view.displayText, "");
  assert.equal(view.activityVisible, true);
  assert.equal(view.model.counts.commentary, 1);
  assert.equal(view.model.counts.actions, 1);
});

test("failed and cancelled replies keep streamed commentary out of the bubble", () => {
  for (const status of ["failed", "cancelled"] as const) {
    const view = buildMessageActivityView(
      message({
        status,
        content: "partial answer",
        toolCalls: [call({ status: status === "failed" ? "failed" : "cancelled", isError: status === "failed" })],
        activity: activity(
          [
            rangeEntry({
              id: "seg_1",
              kind: "commentary",
              round: 2,
              range: { source: "text", start: 0, end: 14 },
            }),
            {
              id: "call_1",
              kind: "action",
              round: 1,
              placement: "tool_boundary",
            },
          ],
          [
            { number: 1, boundary: "tool_calls" },
            { number: 2, boundary: status },
          ],
        ),
      }),
    );
    assert.equal(view.displayText, "");
    assert.equal(view.activityVisible, true);
    assert.equal(view.model.counts.errors, status === "failed" ? 1 : 0);
  }
});

test("legacy messages preserve content and render stable legacy order without timing", () => {
  const view = buildMessageActivityView(
    message({
      content: "legacy answer",
      reasoning: "old thoughts",
      toolCalls: [
        call({ id: "old_1", name: "legacy_tool", status: "completed", durationMs: 0 }),
      ],
    }),
  );
  assert.equal(view.displayText, "legacy answer");
  assert.equal(view.activityVisible, true);
  assert.equal(view.model.summaryText, "Thought · 1 call");
  assert.deepEqual(
    view.model.rows.map((row) => row.label),
    ["Thought", "legacy_tool"],
  );
  assert.equal(view.model.rows[0].preview, null);
  assert.equal(view.model.rows[0].members[0].text, "old thoughts");
  assert.equal(view.model.rows[0].durationText, null);
  assert.equal(view.model.rows[1].durationText, null);
  assert.equal(view.model.rows[1].members[0].statusLabel, "Completed");

  const plainLegacy = buildMessageActivityView(message({ content: "plain reply" }));
  assert.equal(plainLegacy.activityVisible, false);
  assert.equal(plainLegacy.displayText, "plain reply");
});

test("unknown versions and entry kinds fall back to generic rows and preserve content", () => {
  const future = buildMessageActivityView(
    message({
      content: "kept content",
      activity: activity(
        [{ id: "generic", kind: "generic", round: 0, placement: "unknown" }],
        [],
        2,
      ),
    }),
  );
  assert.equal(future.displayText, "kept content");
  assert.equal(future.activityVisible, true);
  assert.equal(future.model.counts.generic, 1);
  assert.equal(future.model.rows[0].label, "Activity");

  const unknownKind = buildMessageActivityView(
    message({
      content: "also kept",
      activity: activity(
        [
          {
            id: "x1",
            kind: "future-kind",
            round: 1,
            placement: "round",
            metadata: { label: "Skill result" },
          },
        ],
        [{ number: 1, boundary: "completed" }],
      ),
    }),
  );
  assert.equal(unknownKind.displayText, "also kept");
  assert.equal(unknownKind.model.rows[0].label, "Skill result");
  assert.equal(unknownKind.model.rows[0].kind, "generic");
});

test("metadata groups actions and unknown metadata falls back to tool name", () => {
  const view = buildMessageActivityView(
    message({
      status: "completed",
      content: "",
      toolCalls: [
        call({ id: "a1", name: "create_conversation" }),
        call({ id: "a2", name: "create_conversation" }),
        call({ id: "a3", name: "other_tool" }),
        call({ id: "a4", name: "other_tool" }),
      ],
      activity: activity(
        [
          {
            id: "a1",
            kind: "action",
            round: 1,
            placement: "tool_boundary",
            metadata: { label: "Create conversation", group: "conversation" },
          },
          {
            id: "a2",
            kind: "action",
            round: 1,
            placement: "tool_boundary",
            metadata: { label: "Create conversation", group: "conversation" },
          },
          {
            id: "a3",
            kind: "action",
            round: 1,
            placement: "tool_boundary",
            metadata: { label: "Same label", group: "one" },
          },
          {
            id: "a4",
            kind: "action",
            round: 1,
            placement: "tool_boundary",
            metadata: { label: "Same label", group: "two" },
          },
        ],
        [
          { number: 1, boundary: "tool_calls" },
          { number: 2, boundary: "completed" },
        ],
      ),
    }),
  );
  assert.deepEqual(
    view.model.rows.map((row) => ({ label: row.label, grouped: row.grouped, count: row.count })),
    [
      { label: "create_conversation", grouped: true, count: 2 },
      { label: "other_tool", grouped: false, count: 1 },
      { label: "other_tool", grouped: false, count: 1 },
    ],
  );
  assert.equal(view.model.summaryText, "Created 2 conversations · 2 calls");
});

test("missing action records and unobserved durations stay absent, never zero", () => {
  const view = buildMessageActivityView(
    message({
      content: "",
      toolCalls: [call({ id: "call_1", status: "completed", durationMs: 99 })],
      activity: activity(
        [
          {
            id: "call_1",
            kind: "action",
            round: 1,
            placement: "tool_boundary",
            metadata: { label: "Create conversation", group: "conversation" },
          },
          {
            id: "missing_call",
            kind: "action",
            round: 1,
            placement: "tool_boundary",
            metadata: { label: "Search", group: "search" },
          },
        ],
        [
          { number: 1, boundary: "tool_calls" },
          { number: 2, boundary: "completed" },
        ],
      ),
    }),
  );
  const known = view.model.rows.find((row) => row.label === "create_conversation");
  assert.equal(known?.durationText, null);
  assert.equal(known?.members[0].arguments, '{"title":"Notes"}');
  const missing = view.model.rows.find((row) => row.label === "Search");
  assert.equal(missing?.durationText, null);
  assert.equal(missing?.members[0].statusLabel, null);
  assert.equal(missing?.members[0].result, null);
  assert.equal(missing?.members[0].arguments, null);
  assert.equal(missing?.members[0].durationText, null);
});

test("measured zero duration and reasoning durations are shown", () => {
  const view = buildMessageActivityView(
    message({
      content: "",
      reasoning: "think",
      activity: activity(
        [
          rangeEntry({
            id: "seg_1",
            kind: "reasoning",
            round: 1,
            range: { source: "reasoning", start: 0, end: 5 },
            timing: { durationMs: 0 },
          }),
          {
            id: "call_1",
            kind: "action",
            round: 1,
            placement: "tool_boundary",
            timing: { durationMs: 0 },
          },
        ],
        [
          { number: 1, boundary: "tool_calls" },
          { number: 2, boundary: "completed" },
        ],
      ),
    }),
  );
  assert.equal(
    view.model.summary.find((item) => item.key === "reasoning")?.text,
    "Thought for 0 ms",
  );
  assert.equal(view.model.rows[1].durationText, "0 ms");
});

test("UTF-8 ranges slice multibyte content and reject non-boundary ranges", () => {
  const text = "Привет 🌍!";
  assert.equal(utf8ByteLength(text), 18);
  assert.deepEqual(sliceUtf8Bytes(text, 0, 12), { valid: true, partial: false, text: "Привет" });
  assert.equal(sliceUtf8Bytes(text, 13, 17).text, "🌍");
  assert.equal(sliceUtf8Bytes(text, 12, 17).text, " 🌍");
  assert.deepEqual(sliceUtf8Bytes(text, 0, 99), { valid: true, partial: true, text });
  assert.deepEqual(sliceUtf8Bytes(text, 1, 2).valid, false);
  assert.deepEqual(sliceUtf8Bytes(text, 13, 14).valid, false);
  assert.equal(sliceUtf8Bytes(text, 0, 6).text, "При");
  assert.equal(sliceUtf8Bytes("", 0, 4).partial, true);

  const view = buildMessageActivityView(
    message({
      content: `${text} final`,
      activity: activity(
        [
          rangeEntry({
            id: "seg_1",
            kind: "commentary",
            round: 1,
            range: { source: "text", start: 0, end: 18 },
          }),
          rangeEntry({
            id: "seg_2",
            kind: "final",
            round: 2,
            range: { source: "text", start: 18, end: 24 },
          }),
        ],
        [
          { number: 1, boundary: "tool_calls" },
          { number: 2, boundary: "completed" },
        ],
      ),
    }),
  );
  assert.equal(view.displayText, " final");
  assert.equal(view.model.rows[0].preview, text);
});

test("invalid final ranges fall back to canonical content", () => {
  const validPrefix = buildMessageActivityView(
    message({
      content: "recover me",
      activity: activity(
        [
          rangeEntry({
            id: "seg_1",
            kind: "final",
            round: 1,
            range: { source: "text", start: 0, end: 3 },
          }),
        ],
        [{ number: 1, boundary: "completed" }],
      ),
    }),
  );
  assert.equal(validPrefix.displayText, "rec");

  const invalidSource = buildMessageActivityView(
    message({
      content: "recover me",
      activity: activity(
        [
          rangeEntry({
            id: "seg_1",
            kind: "final",
            round: 1,
            range: { source: "reasoning", start: 0, end: 3 },
          }),
        ],
        [{ number: 1, boundary: "completed" }],
      ),
    }),
  );
  assert.equal(invalidSource.displayText, "recover me");

  const outOfRange = buildMessageActivityView(
    message({
      content: "recover me",
      activity: activity(
        [
          rangeEntry({
            id: "seg_1",
            kind: "final",
            round: 1,
            range: { source: "text", start: 0, end: 999 },
          }),
        ],
        [{ number: 1, boundary: "completed" }],
      ),
    }),
  );
  assert.equal(outOfRange.displayText, "recover me");

  const missingRounds = buildMessageActivityView(
    message({
      content: "kept",
      activity: activity([
        rangeEntry({
          id: "seg_1",
          kind: "commentary",
          round: 1,
          range: { source: "text", start: 0, end: 4 },
        }),
      ]),
    }),
  );
  assert.equal(missingRounds.displayText, "kept");

  const missingCommentaryRange = buildMessageActivityView(
    message({
      content: "kept me",
      activity: activity(
        [{ id: "seg_1", kind: "commentary", round: 1, placement: "round" }],
        [{ number: 1, boundary: "completed" }],
      ),
    }),
  );
  assert.equal(missingCommentaryRange.displayText, "kept me");
  assert.equal(missingCommentaryRange.activityVisible, true);
});

test("terminal status with an open round keeps content until the closing update arrives", () => {
  const view = buildMessageActivityView(
    message({
      status: "completed",
      content: "final text",
      activity: activity(
        [
          rangeEntry({
            id: "seg_1",
            kind: "commentary",
            round: 1,
            range: { source: "text", start: 0, end: 10 },
          }),
        ],
        [{ number: 1, boundary: "open" }],
      ),
    }),
  );
  assert.equal(view.displayText, "final text");
});

test("user messages ignore activity and stream final segments concatenated in order", () => {
  const user = buildMessageActivityView({
    ...message({ role: "user", content: "hello" }),
    activity: activity([], []),
  });
  assert.equal(user.displayText, "hello");
  assert.equal(user.activityVisible, false);

  const split = buildMessageActivityView(
    message({
      content: "one two",
      activity: activity(
        [
          rangeEntry({
            id: "f1",
            kind: "final",
            round: 1,
            range: { source: "text", start: 0, end: 3 },
          }),
          rangeEntry({
            id: "f2",
            kind: "final",
            round: 1,
            range: { source: "text", start: 4, end: 7 },
          }),
        ],
        [{ number: 1, boundary: "completed" }],
      ),
    }),
  );
  assert.equal(split.displayText, "onetwo");
});
