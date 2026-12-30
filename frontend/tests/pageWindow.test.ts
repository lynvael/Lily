import { test } from "node:test";
import assert from "node:assert/strict";
import {
  appendNewerWindow,
  appendOlderWindow,
  createNewestWindow,
  MAX_PAGE_WINDOW_PAGES,
  updateWindowItems,
} from "../src/shared/lib/pageWindow.ts";
import { mergeReconcileMessages } from "../src/entities/conversation/chatHistory.ts";
import type { Message } from "../src/shared/api/backend.ts";
import {
  mergeRecoveredText,
  restoreDraftText,
} from "../src/entities/conversation/chatDraft.ts";

interface Item {
  id: string;
}

const keyOf = (item: Item): string => item.id;

function items(ids: string[]): Item[] {
  return ids.map((id) => ({ id }));
}

test("newest window keeps chronological items and opaque cursors", () => {
  const window = createNewestWindow(
    { items: items(["c", "d"]), olderCursor: "older-1", newerCursor: "" },
    keyOf,
  );
  assert.deepEqual(
    window.items.map((item) => item.id),
    ["c", "d"],
  );
  assert.equal(window.olderCursor, "older-1");
  assert.equal(window.newerCursor, "");
});

test("older and newer pages prepend/append with dedup by key", () => {
  let window = createNewestWindow(
    { items: items(["m3", "m4"]), olderCursor: "c2", newerCursor: "" },
    keyOf,
  );
  window = appendOlderWindow(
    window,
    { items: items(["m1", "m2", "m3"]), olderCursor: "c1", newerCursor: "n1" },
    keyOf,
  );
  assert.deepEqual(
    window.items.map((item) => item.id),
    ["m1", "m2", "m3", "m4"],
  );
  assert.equal(window.olderCursor, "c1");

  window = appendNewerWindow(
    window,
    { items: items(["m4", "m5"]), olderCursor: "c4", newerCursor: "" },
    keyOf,
  );
  assert.deepEqual(
    window.items.map((item) => item.id),
    ["m1", "m2", "m3", "m4", "m5"],
  );
  assert.equal(window.newerCursor, "");
});

test("window pages stay bounded and drop the opposite edge", () => {
  let window = createNewestWindow(
    { items: items(["p4"]), olderCursor: "c4", newerCursor: "" },
    keyOf,
  );
  for (let page = 3; page >= 1; page -= 1) {
    window = appendOlderWindow(
      window,
      {
        items: items([`p${page}`]),
        olderCursor: `c${page}`,
        newerCursor: `n${page}`,
      },
      keyOf,
      MAX_PAGE_WINDOW_PAGES,
    );
  }
  window = appendOlderWindow(
    window,
    { items: items(["p0"]), olderCursor: "c0", newerCursor: "n0" },
    keyOf,
    MAX_PAGE_WINDOW_PAGES,
  );
  assert.equal(window.pages.length, MAX_PAGE_WINDOW_PAGES);
  assert.deepEqual(
    window.items.map((item) => item.id),
    ["p0", "p1", "p2", "p3"],
  );
  assert.equal(window.olderCursor, "c0");
});

test("updating window items keeps paging metadata", () => {
  const window = createNewestWindow(
    { items: items(["a"]), olderCursor: "c1", newerCursor: "" },
    keyOf,
  );
  const next = updateWindowItems(window, items(["a", "b"]));
  assert.deepEqual(
    next.items.map((item) => item.id),
    ["a", "b"],
  );
  assert.equal(next.olderCursor, "c1");
});

test("reconcile keeps older prefix and drops optimistic placeholders", () => {
  const message = (id: string, status: Message["status"] = "completed"): Message => ({
    id,
    role: id.startsWith("u") ? "user" : "assistant",
    content: id,
    reasoning: "",
    toolCalls: [],
    status,
    createdAt: "2026-12-30T10:00:00.000Z",
    updatedAt: "2026-12-30T10:00:00.000Z",
    stats: null,
  });
  const current = [message("older"), message("temp_1"), message("a2", "streaming")];
  const snapshot = [message("u2"), message("a2", "completed")];
  const merged = mergeReconcileMessages(
    snapshot,
    current,
    (id) => id === "a2" || id === "temp_1",
    new Set(["temp_1"]),
  );
  assert.deepEqual(
    merged.map((item) => item.id),
    ["older", "u2", "a2"],
  );
  assert.equal(merged[2].status, "completed");
});

test("draft restore never overwrites a newer draft", () => {
  assert.equal(restoreDraftText("", "failed text"), "failed text");
  assert.equal(restoreDraftText("newer", "failed text"), "newer");
  assert.equal(restoreDraftText("", ""), "");
});

test("recovered voice text merges into the typed draft without overwriting it", () => {
  assert.equal(mergeRecoveredText("", "hello there"), "hello there");
  assert.equal(mergeRecoveredText("   ", "hello there"), "hello there");
  assert.equal(mergeRecoveredText("typed", "hello there"), "typed hello there");
  assert.equal(mergeRecoveredText("typed ", "hello there"), "typed hello there");
  assert.equal(mergeRecoveredText("typed\n", "hello there"), "typed\nhello there");
  assert.equal(mergeRecoveredText("typed", "  hello  "), "typed hello");
  assert.equal(mergeRecoveredText("typed", "   "), "typed");
  assert.equal(mergeRecoveredText("", ""), "");
});

test("empty newest page keeps its older cursor and stays paged", () => {
  const window = createNewestWindow(
    { items: [], olderCursor: "older-1", newerCursor: "" },
    keyOf,
  );
  assert.equal(window.olderCursor, "older-1");
  assert.equal(window.newerCursor, "");
  assert.equal(window.items.length, 0);

  const next = appendOlderWindow(
    window,
    { items: items(["m1"]), olderCursor: "", newerCursor: "newer-1" },
    keyOf,
  );
  assert.deepEqual(
    next.items.map((item) => item.id),
    ["m1"],
  );
  assert.equal(next.olderCursor, "");
  assert.equal(next.newerCursor, "newer-1");
});

test("older pages advance through empty pages and end without looping", () => {
  let window = createNewestWindow(
    { items: items(["m3"]), olderCursor: "c1", newerCursor: "" },
    keyOf,
  );
  window = appendOlderWindow(
    window,
    { items: [], olderCursor: "c2", newerCursor: "n2" },
    keyOf,
  );
  assert.deepEqual(
    window.items.map((item) => item.id),
    ["m3"],
  );
  assert.equal(window.olderCursor, "c2");
  assert.equal(window.newerCursor, "");

  window = appendOlderWindow(
    window,
    { items: items(["m1", "m2"]), olderCursor: "c3", newerCursor: "n3" },
    keyOf,
  );
  assert.deepEqual(
    window.items.map((item) => item.id),
    ["m1", "m2", "m3"],
  );
  assert.equal(window.olderCursor, "c3");
  assert.equal(window.newerCursor, "");

  window = appendOlderWindow(
    window,
    { items: [], olderCursor: "c4", newerCursor: "n4" },
    keyOf,
  );
  assert.equal(window.olderCursor, "c4");
  assert.deepEqual(
    window.items.map((item) => item.id),
    ["m1", "m2", "m3"],
  );

  window = appendOlderWindow(
    window,
    { items: [], olderCursor: "", newerCursor: "n5" },
    keyOf,
  );
  assert.equal(window.olderCursor, "");
  assert.equal(window.newerCursor, "");
});

test("multiple empty older pages keep the window bounded and the last non-empty page", () => {
  let window = createNewestWindow(
    { items: items(["m3"]), olderCursor: "c0", newerCursor: "" },
    keyOf,
    MAX_PAGE_WINDOW_PAGES,
  );
  for (let index = 1; index <= MAX_PAGE_WINDOW_PAGES + 2; index += 1) {
    window = appendOlderWindow(
      window,
      { items: [], olderCursor: `c${index}`, newerCursor: `n${index}` },
      keyOf,
      MAX_PAGE_WINDOW_PAGES,
    );
  }
  assert.equal(window.pages.length, 1);
  assert.deepEqual(
    window.items.map((item) => item.id),
    ["m3"],
  );
  assert.equal(window.olderCursor, `c${MAX_PAGE_WINDOW_PAGES + 2}`);
  assert.equal(window.newerCursor, "");
});

test("newer pages advance through empty pages and end without looping", () => {
  let window = createNewestWindow(
    { items: items(["m1"]), olderCursor: "o1", newerCursor: "n1" },
    keyOf,
  );
  window = appendNewerWindow(
    window,
    { items: [], olderCursor: "o2", newerCursor: "n2" },
    keyOf,
  );
  assert.equal(window.newerCursor, "n2");
  assert.equal(window.olderCursor, "o1");

  window = appendNewerWindow(
    window,
    { items: items(["m2", "m3"]), olderCursor: "o3", newerCursor: "n3" },
    keyOf,
  );
  assert.deepEqual(
    window.items.map((item) => item.id),
    ["m1", "m2", "m3"],
  );
  assert.equal(window.newerCursor, "n3");
  assert.equal(window.olderCursor, "o1");

  window = appendNewerWindow(
    window,
    { items: [], olderCursor: "o4", newerCursor: "" },
    keyOf,
  );
  assert.equal(window.newerCursor, "");
  assert.equal(window.olderCursor, "o1");

  const noOp = appendNewerWindow(
    window,
    { items: [], olderCursor: "o5", newerCursor: "" },
    keyOf,
  );
  assert.equal(noOp.newerCursor, "");
  assert.equal(noOp.olderCursor, "o1");
});

test("empty-newer traversal metadata survives a later bounded trim", () => {
  let window = createNewestWindow(
    { items: items(["m2"]), olderCursor: "o1", newerCursor: "n1" },
    keyOf,
    2,
  );
  window = appendOlderWindow(
    window,
    { items: items(["m1"]), olderCursor: "o0", newerCursor: "n0" },
    keyOf,
    2,
  );
  window = appendNewerWindow(
    window,
    { items: [], olderCursor: "o9", newerCursor: "n9" },
    keyOf,
    2,
  );
  assert.equal(window.newerCursor, "n9");
  assert.equal(window.olderCursor, "o0");

  window = appendOlderWindow(
    window,
    { items: items(["m0"]), olderCursor: "o-1", newerCursor: "n-1" },
    keyOf,
    2,
  );
  assert.equal(window.pages.length, 2);
  assert.deepEqual(
    window.items.map((item) => item.id),
    ["m0", "m1"],
  );
  assert.equal(window.olderCursor, "o-1");
  assert.equal(window.newerCursor, "n0");
});
