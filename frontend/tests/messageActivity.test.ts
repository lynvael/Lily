import { test } from "node:test";
import assert from "node:assert/strict";
import type {
  MessageActivity,
  MessageActivityEntry,
  MessageActivityRound,
} from "../src/shared/api/backend.ts";
import {
  applyActivityUpdate,
  mergeActivityIndex,
  upsertActivityEntries,
  upsertActivityRounds,
} from "../src/entities/conversation/messageActivity.ts";

function entry(
  id: string,
  overrides: Partial<MessageActivityEntry> = {},
): MessageActivityEntry {
  return {
    id,
    kind: "commentary",
    round: 1,
    placement: "round",
    ...overrides,
  };
}

function round(number: number, boundary: string): MessageActivityRound {
  return { number, boundary };
}

function index(
  entries: MessageActivityEntry[],
  rounds: MessageActivityRound[] = [],
  version = 1,
): MessageActivity {
  return { version, entries, rounds };
}

test("entries upsert by stable id in place and append new entries", () => {
  const current = [entry("a"), entry("b")];
  const incoming = [
    entry("b", { kind: "final", range: { source: "text", start: 0, end: 3 } }),
    entry("c"),
    entry("a", { timing: { durationMs: 5 } }),
  ];
  const next = upsertActivityEntries(current, incoming);
  assert.deepEqual(
    next.map((item) => item.id),
    ["a", "b", "c"],
  );
  assert.equal(next[1].kind, "final");
  assert.deepEqual(next[0].timing, { durationMs: 5 });
  assert.equal(current[1].kind, "commentary");
  assert.equal(upsertActivityEntries(current, []), current);
  assert.deepEqual(upsertActivityEntries(current, [entry("")]).map((item) => item.id), [
    "a",
    "b",
  ]);
});

test("rounds upsert by number, replace in place and stay ordered", () => {
  const current = [round(1, "tool_calls"), round(2, "open")];
  const next = upsertActivityRounds(current, [
    round(2, "completed"),
    round(3, "unknown"),
    round(0, "open"),
  ]);
  assert.deepEqual(
    next.map((item) => [item.number, item.boundary]),
    [
      [1, "tool_calls"],
      [2, "completed"],
      [3, "unknown"],
    ],
  );
  assert.equal(current[1].boundary, "open");
  const outOfOrder = upsertActivityRounds([round(2, "open")], [round(1, "tool_calls")]);
  assert.deepEqual(outOfOrder.map((item) => item.number), [1, 2]);
  assert.equal(upsertActivityRounds(current, []), current);
});

test("applyActivityUpdate creates versioned indexes and preserves entry order", () => {
  const first = applyActivityUpdate(undefined, [entry("seg_1")], [round(1, "open")]);
  assert.deepEqual(first, index([entry("seg_1")], [round(1, "open")]));
  const second = applyActivityUpdate(
    first,
    [entry("seg_1", { range: { source: "text", start: 0, end: 5 } }), entry("call_1", { kind: "action" })],
    [round(1, "tool_calls")],
  );
  assert.deepEqual(
    second.entries.map((item) => item.id),
    ["seg_1", "call_1"],
  );
  assert.equal(second.rounds[0].boundary, "tool_calls");
  assert.equal(first.entries[0].range, undefined);
});

test("mergeActivityIndex keeps snapshot order, unions live entries and prefers live only when touched", () => {
  const snapshot = index(
    [entry("a", { kind: "commentary" }), entry("b")],
    [round(1, "tool_calls"), round(2, "open")],
  );
  const live = index(
    [
      entry("b", { kind: "final", range: { source: "text", start: 0, end: 4 } }),
      entry("a", { kind: "commentary", timing: { durationMs: 9 } }),
      entry("c", { kind: "action" }),
    ],
    [round(2, "completed"), round(3, "unknown")],
  );

  const untouched = mergeActivityIndex(snapshot, live, false);
  assert.deepEqual(
    untouched?.entries.map((item) => [item.id, item.kind]),
    [
      ["a", "commentary"],
      ["b", "commentary"],
      ["c", "action"],
    ],
  );
  assert.equal(untouched?.entries[0].timing, undefined);
  assert.deepEqual(untouched?.rounds.map((item) => item.number), [1, 2, 3]);
  assert.equal(untouched?.rounds[1].boundary, "open");

  const touched = mergeActivityIndex(snapshot, live, true);
  assert.deepEqual(
    touched?.entries.map((item) => [item.id, item.kind]),
    [
      ["a", "commentary"],
      ["b", "final"],
      ["c", "action"],
    ],
  );
  assert.deepEqual(touched?.entries[0].timing, { durationMs: 9 });
  assert.equal(touched?.rounds[1].boundary, "completed");

  const same = mergeActivityIndex(snapshot, snapshot, false);
  assert.equal(same, snapshot);
  assert.equal(mergeActivityIndex(snapshot, undefined, true), snapshot);
  assert.equal(mergeActivityIndex(undefined, live, true), live);
  assert.equal(mergeActivityIndex(undefined, undefined, true), undefined);
});

test("mergeActivityIndex preserves both versions when only one side exists", () => {
  const future = index([entry("generic", { kind: "generic" })], [], 2);
  assert.equal(mergeActivityIndex(undefined, future, false), future);
  assert.equal(mergeActivityIndex(future, undefined, true), future);
});
