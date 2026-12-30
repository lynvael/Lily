import { test } from "node:test";
import assert from "node:assert/strict";
import {
  buildReplyActivityModel,
  type ReplyActivityEntryInput,
  type ReplyActivityInput,
} from "../src/pages/chat/timeline/activityModel.ts";

function entry(
  value: Partial<ReplyActivityEntryInput> & Pick<ReplyActivityEntryInput, "id" | "kind">,
): ReplyActivityEntryInput {
  return { ...value };
}

function input(
  entries: ReplyActivityEntryInput[],
  overrides: Partial<ReplyActivityInput> = {},
): ReplyActivityInput {
  return {
    messageId: "msg-1",
    replyStatus: "completed",
    entries,
    ...overrides,
  };
}

test("final-only and empty replies produce no activity UI", () => {
  const finalOnly = buildReplyActivityModel(
    input([entry({ id: "f1", kind: "final", text: "final answer" })]),
  );
  assert.equal(finalOnly.visible, false);
  assert.deepEqual(finalOnly.summary, []);
  assert.equal(finalOnly.summaryText, "");
  assert.deepEqual(finalOnly.rows, []);
  assert.deepEqual(finalOnly.counts, {
    reasoning: 0,
    commentary: 0,
    actions: 0,
    generic: 0,
    running: 0,
    completed: 0,
    failed: 0,
    cancelled: 0,
    errors: 0,
  });

  const empty = buildReplyActivityModel(input([]));
  assert.equal(empty.visible, false);
  assert.deepEqual(empty.rows, []);
});

test("separates reasoning, commentary and actions and never duplicates final text", () => {
  const model = buildReplyActivityModel(
    input([
      entry({ id: "r1", kind: "reasoning", text: "think" }),
      entry({ id: "c1", kind: "commentary", text: "checking files" }),
      entry({
        id: "a1",
        kind: "action",
        name: "search_notes",
        status: "completed",
      }),
      entry({ id: "f1", kind: "final", text: "final answer" }),
    ]),
  );

  assert.equal(model.visible, true);
  assert.equal(model.messageId, "msg-1");
  assert.equal(model.live, false);
  assert.equal(model.counts.reasoning, 1);
  assert.equal(model.counts.commentary, 1);
  assert.equal(model.counts.actions, 1);
  assert.equal(model.counts.generic, 0);
  assert.equal(model.summaryText, "Thought · 1 call");
  assert.deepEqual(
    model.summary.map((item) => item.key),
    ["reasoning", "calls"],
  );
  assert.deepEqual(model.summary[0].runs, [{ text: "Thought", tone: "muted" }]);
  assert.deepEqual(
    model.rows.map((row) => ({ label: row.label, mono: row.monospace, kind: row.kind })),
    [
      { label: "Thought", mono: false, kind: "reasoning" },
      { label: "Commentary", mono: false, kind: "commentary" },
      { label: "search_notes", mono: true, kind: "action" },
    ],
  );
  assert.equal(model.rows[0].preview, null);
  assert.equal(model.rows[1].preview, "checking files");
  assert.equal(
    model.rows.some((row) => row.preview === "final answer"),
    false,
  );
});

test("live summary shows the running operation and settled replies drop it", () => {
  const runningAction = buildReplyActivityModel(
    input(
      [
        entry({ id: "r1", kind: "reasoning", text: "plan", status: "completed" }),
        entry({ id: "a1", kind: "action", name: "search_web", status: "running" }),
      ],
      { replyStatus: "streaming" },
    ),
  );
  assert.equal(runningAction.live, true);
  assert.equal(runningAction.summary[0].key, "current");
  assert.equal(runningAction.summary[0].text, "Running search_web");
  assert.deepEqual(runningAction.summary[0].runs, [
    { text: "Running ", tone: "muted" },
    { text: "search_web", tone: "mono" },
  ]);

  const runningReasoning = buildReplyActivityModel(
    input([entry({ id: "r1", kind: "reasoning", status: "running" })], {
      replyStatus: "streaming",
    }),
  );
  assert.equal(runningReasoning.summary[0].text, "Thinking…");

  const override = buildReplyActivityModel(
    input([entry({ id: "r1", kind: "reasoning", status: "running" })], {
      replyStatus: "streaming",
      currentOperation: "Waiting for provider",
    }),
  );
  assert.equal(override.summary[0].text, "Waiting for provider");
  assert.deepEqual(override.summary[0].runs, [
    { text: "Waiting for provider", tone: "muted" },
  ]);

  const settled = buildReplyActivityModel(
    input([entry({ id: "a1", kind: "action", name: "search_web", status: "running" })]),
  );
  assert.equal(settled.summary.some((item) => item.key === "current"), false);
});

test("errors are counted from failed status or isError and visible in the summary", () => {
  const twoErrors = buildReplyActivityModel(
    input([
      entry({ id: "a1", kind: "action", name: "alpha", status: "completed", isError: true }),
      entry({ id: "a2", kind: "action", name: "beta", status: "failed" }),
      entry({ id: "a3", kind: "action", name: "gamma", status: "completed" }),
    ]),
  );
  assert.equal(twoErrors.counts.failed, 1);
  assert.equal(twoErrors.counts.errors, 2);
  const errorItem = twoErrors.summary.find((item) => item.key === "errors");
  assert.deepEqual(errorItem, {
    key: "errors",
    text: "2 errors",
    runs: [
      { text: "2", tone: "error" },
      { text: " errors", tone: "muted" },
    ],
  });

  const oneError = buildReplyActivityModel(
    input([entry({ id: "a1", kind: "action", name: "alpha", status: "failed" })]),
  );
  assert.equal(oneError.summary.find((item) => item.key === "errors")?.text, "1 error");
});

test("durations appear only when measured and never become zero when unknown", () => {
  const measured = buildReplyActivityModel(
    input([
      entry({ id: "r1", kind: "reasoning", text: "think", durationMs: 1200 }),
      entry({ id: "a1", kind: "action", name: "alpha", status: "completed", durationMs: 0 }),
      entry({ id: "a2", kind: "action", name: "beta", status: "completed" }),
    ]),
  );
  assert.equal(
    measured.summary.find((item) => item.key === "reasoning")?.text,
    "Thought for 1.2 s",
  );
  assert.equal(measured.rows[0].durationText, "1.2 s");
  assert.equal(measured.rows[1].durationText, "0 ms");
  assert.equal(measured.rows[2].durationText, null);

  const unknown = buildReplyActivityModel(
    input([
      entry({ id: "r1", kind: "reasoning", text: "think", durationMs: -5 }),
      entry({
        id: "a1",
        kind: "action",
        name: "alpha",
        status: "completed",
        durationMs: Number.NaN,
      }),
    ]),
  );
  assert.equal(unknown.summary.find((item) => item.key === "reasoning")?.text, "Thought");
  assert.equal(unknown.rows[0].durationText, null);
  assert.equal(unknown.rows[0].members[0].durationText, null);
  assert.equal(unknown.rows[1].durationText, null);
});

test("adjacent equivalent actions group while every member stays individually reachable", () => {
  const model = buildReplyActivityModel(
    input([
      entry({
        id: "a1",
        kind: "action",
        name: "search_notes",
        status: "completed",
        durationMs: 100,
        arguments: '{"title":"one"}',
        result: '{"ok":true}',
      }),
      entry({
        id: "a2",
        kind: "action",
        name: "search_notes",
        status: "completed",
        durationMs: 200,
        arguments: '{"title":"two"}',
      }),
      entry({ id: "a3", kind: "action", name: "search_notes", status: "failed" }),
      entry({ id: "a4", kind: "action", name: "other_tool", status: "completed" }),
      entry({ id: "a5", kind: "action", name: "search_notes", status: "completed" }),
    ]),
  );

  assert.equal(model.counts.actions, 5);
  assert.equal(model.rows.length, 4);
  const group = model.rows[0];
  assert.equal(group.grouped, true);
  assert.equal(group.count, 2);
  assert.equal(group.id, "group:a1");
  assert.equal(group.monospace, true);
  assert.equal(group.durationText, "300 ms");
  assert.deepEqual(
    group.members.map((member) => member.id),
    ["a1", "a2"],
  );
  assert.equal(group.members[0].arguments, '{"title":"one"}');
  assert.equal(group.members[0].result, '{"ok":true}');
  assert.equal(group.members[1].result, null);
  assert.deepEqual(
    model.rows.map((row) => ({ id: row.id, count: row.count, grouped: row.grouped })),
    [
      { id: "group:a1", count: 2, grouped: true },
      { id: "entry:a3", count: 1, grouped: false },
      { id: "entry:a4", count: 1, grouped: false },
      { id: "entry:a5", count: 1, grouped: false },
    ],
  );
  assert.equal(model.rows[2].monospace, true);
});

test("grouping respects tool name and outcome shape", () => {
  const model = buildReplyActivityModel(
    input([
      entry({ id: "a1", kind: "action", name: "alpha", status: "completed" }),
      entry({ id: "a2", kind: "action", name: "alpha", status: "failed" }),
      entry({ id: "a3", kind: "action", name: "alpha", status: "completed", truncated: true }),
      entry({ id: "a4", kind: "action", name: "alpha", status: "completed" }),
      entry({ id: "a5", kind: "action", name: "alpha", status: "completed" }),
    ]),
  );
  assert.deepEqual(
    model.rows.map((row) => ({ id: row.id, count: row.count })),
    [
      { id: "entry:a1", count: 1 },
      { id: "entry:a2", count: 1 },
      { id: "entry:a3", count: 1 },
      { id: "group:a4", count: 2 },
    ],
  );
  assert.equal(model.rows[3].durationText, null);
});

test("inline detail data keeps status, error, arguments, result, truncation and text", () => {
  const model = buildReplyActivityModel(
    input([
      entry({
        id: "a1",
        kind: "action",
        name: "",
        status: "failed",
        isError: true,
        arguments: "",
        result: "boom",
        error: "Tool failed",
        truncated: true,
        durationMs: 42,
      }),
      entry({ id: "r1", kind: "reasoning", text: "first\nsecond" }),
      entry({ id: "c1", kind: "commentary", text: "  one   two  " }),
    ]),
  );

  const action = model.rows[0];
  assert.equal(action.label, "tool");
  const member = action.members[0];
  assert.equal(member.statusLabel, "Failed");
  assert.equal(member.durationText, "42 ms");
  assert.equal(member.error, "Tool failed");
  assert.equal(member.arguments, null);
  assert.equal(member.result, "boom");
  assert.equal(member.hasError, true);
  assert.equal(member.truncated, true);
  assert.equal(member.preview, null);

  const reasoning = model.rows[1];
  assert.equal(reasoning.preview, null);
  assert.equal(reasoning.members[0].text, "first\nsecond");
  assert.equal(reasoning.members[0].durationText, null);

  const commentary = model.rows[2];
  assert.equal(commentary.preview, "one two");
  assert.equal(commentary.members[0].text, "  one   two  ");
});

test("unknown kinds fall back to generic entries with semantic labels", () => {
  const model = buildReplyActivityModel(
    input([
      entry({ id: "g1", kind: "future-kind", text: "payload" }),
      entry({ id: "g2", kind: "future-kind-2", label: "Skill result" }),
      entry({ id: "r1", kind: "reasoning", text: "plan" }),
    ]),
  );
  assert.equal(model.counts.generic, 2);
  assert.equal(model.summaryText, "Thought · 2 activities");
  assert.equal(model.rows[0].label, "Activity");
  assert.equal(model.rows[1].label, "Skill result");
  assert.equal(model.rows[0].kind, "generic");
  assert.equal(model.rows[1].kind, "generic");
});

test("status counters accumulate over semantic entries", () => {
  const model = buildReplyActivityModel(
    input(
      [
        entry({ id: "r1", kind: "reasoning", status: "running" }),
        entry({ id: "a1", kind: "action", name: "alpha", status: "completed" }),
        entry({ id: "a2", kind: "action", name: "beta", status: "failed" }),
        entry({ id: "a3", kind: "action", name: "gamma", status: "cancelled" }),
      ],
      { replyStatus: "streaming" },
    ),
  );
  assert.equal(model.counts.running, 1);
  assert.equal(model.counts.completed, 1);
  assert.equal(model.counts.failed, 1);
  assert.equal(model.counts.cancelled, 1);
  assert.equal(model.counts.errors, 1);
});
