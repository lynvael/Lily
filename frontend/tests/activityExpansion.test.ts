import { test } from "node:test";
import assert from "node:assert/strict";
import {
  ACTIVITY_EXPANSION_STORAGE_KEY,
  defaultActivityExpansionStorage,
  isDetailExpanded,
  isGroupExpanded,
  isSummaryExpanded,
  parseActivityExpansion,
  readActivityExpansion,
  replaceMessageExpansion,
  serializeActivityExpansion,
  toggleDetailExpanded,
  toggleGroupExpanded,
  toggleSummaryExpanded,
  writeActivityExpansion,
  type ActivityExpansionState,
  type ActivityExpansionStorage,
} from "../src/pages/chat/timeline/activityExpansion.ts";
import { buildReplyActivityModel } from "../src/pages/chat/timeline/activityModel.ts";

function memoryStorage(initial: Record<string, string> = {}): ActivityExpansionStorage {
  const data = new Map(Object.entries(initial));
  return {
    getItem: (key) => data.get(key) ?? null,
    setItem: (key, value) => {
      data.set(key, value);
    },
  };
}

test("new replies start collapsed", () => {
  const state = readActivityExpansion(memoryStorage());
  assert.deepEqual(state, {});
  assert.equal(isSummaryExpanded(state, "msg-new"), false);
  assert.equal(isGroupExpanded(state, "msg-new", "group:a1"), false);
  assert.equal(isDetailExpanded(state, "msg-new", "a1"), false);
  assert.deepEqual(readActivityExpansion(null), {});
  assert.equal(defaultActivityExpansionStorage(), null);
});

test("toggles store only expanded IDs per message and remove empty entries", () => {
  let state: ActivityExpansionState = {};
  state = toggleSummaryExpanded(state, "msg-1");
  assert.deepEqual(state, { "msg-1": { summary: true } });
  state = toggleGroupExpanded(state, "msg-1", "group:a1");
  state = toggleDetailExpanded(state, "msg-1", "a1");
  assert.deepEqual(state, {
    "msg-1": { summary: true, groups: ["group:a1"], details: ["a1"] },
  });
  const reopened = toggleSummaryExpanded(
    toggleSummaryExpanded(state, "msg-1"),
    "msg-1",
  );
  assert.deepEqual(reopened, state);

  const withoutSummary = toggleSummaryExpanded(state, "msg-1");
  assert.deepEqual(withoutSummary, {
    "msg-1": { groups: ["group:a1"], details: ["a1"] },
  });
  const withoutGroups = toggleGroupExpanded(withoutSummary, "msg-1", "group:a1");
  assert.deepEqual(withoutGroups, { "msg-1": { details: ["a1"] } });
  const withoutDetails = toggleDetailExpanded(withoutGroups, "msg-1", "a1");
  assert.deepEqual(withoutDetails, {});
});

test("toggles are immutable and keep other messages and IDs", () => {
  const initial = {
    "msg-1": { summary: true as const, details: ["a1"] },
  };
  const next = toggleDetailExpanded(initial, "msg-2", "b1");
  assert.deepEqual(initial, { "msg-1": { summary: true, details: ["a1"] } });
  assert.deepEqual(next, {
    "msg-1": { summary: true, details: ["a1"] },
    "msg-2": { details: ["b1"] },
  });
  assert.equal(toggleSummaryExpanded(initial, ""), initial);
  assert.equal(toggleGroupExpanded(initial, "msg-1", ""), initial);
  assert.equal(toggleDetailExpanded(initial, "", "a1"), initial);
});

test("expansion survives storage reload and merge", () => {
  const storage = memoryStorage();
  let state = toggleSummaryExpanded({}, "msg-1");
  state = toggleGroupExpanded(state, "msg-1", "group:a1");
  state = toggleDetailExpanded(state, "msg-1", "a1");
  writeActivityExpansion(state, storage);

  const reloaded = readActivityExpansion(storage);
  assert.deepEqual(reloaded, state);
  assert.equal(isSummaryExpanded(reloaded, "msg-1"), true);
  assert.equal(isGroupExpanded(reloaded, "msg-1", "group:a1"), true);
  assert.equal(isDetailExpanded(reloaded, "msg-1", "a1"), true);

  const next = toggleSummaryExpanded({}, "msg-2");
  const merged = replaceMessageExpansion(reloaded, "msg-2", next["msg-2"]);
  writeActivityExpansion(merged, storage);
  assert.deepEqual(readActivityExpansion(storage), {
    "msg-1": { summary: true, groups: ["group:a1"], details: ["a1"] },
    "msg-2": { summary: true },
  });

  const cleared = replaceMessageExpansion(merged, "msg-2", {});
  assert.equal("msg-2" in cleared, false);
});

test("malformed stored state is ignored and serialization keeps only valid IDs", () => {
  assert.deepEqual(parseActivityExpansion(null), {});
  assert.deepEqual(parseActivityExpansion(""), {});
  assert.deepEqual(parseActivityExpansion("not json"), {});
  assert.deepEqual(parseActivityExpansion("[]"), {});
  assert.deepEqual(parseActivityExpansion('"text"'), {});
  assert.deepEqual(
    parseActivityExpansion(
      JSON.stringify({
        "": { summary: true },
        bad: "value",
        "msg-1": {
          summary: false,
          groups: ["g1", "g1", "", 3],
          details: ["a1", null, "a2"],
          unknown: "ignored",
        },
        "msg-2": { summary: true, groups: [] },
      }),
    ),
    {
      "msg-1": { groups: ["g1"], details: ["a1", "a2"] },
      "msg-2": { summary: true },
    },
  );

  const serialized = serializeActivityExpansion({
    "msg-1": { summary: true, groups: [], details: ["a1", "a1"] },
    "msg-2": {},
  });
  assert.deepEqual(JSON.parse(serialized), {
    "msg-1": { summary: true, details: ["a1"] },
  });
});

test("storage failures never throw and reads return empty state", () => {
  const failing: ActivityExpansionStorage = {
    getItem: () => {
      throw new Error("blocked");
    },
    setItem: () => {
      throw new Error("full");
    },
  };
  assert.deepEqual(readActivityExpansion(failing), {});
  assert.doesNotThrow(() =>
    writeActivityExpansion(toggleSummaryExpanded({}, "msg-1"), failing),
  );
  assert.doesNotThrow(() => writeActivityExpansion({}, null));
  assert.doesNotThrow(() => readActivityExpansion(null));
});

test("only IDs are stored and stale IDs never match current model rows", () => {
  const storage = memoryStorage();
  let state = toggleSummaryExpanded({}, "msg-1");
  state = toggleGroupExpanded(state, "msg-1", "stale-group");
  state = toggleDetailExpanded(state, "msg-1", "stale-detail");
  writeActivityExpansion(state, storage);

  const raw = storage.getItem(ACTIVITY_EXPANSION_STORAGE_KEY);
  assert.deepEqual(JSON.parse(raw ?? "{}"), {
    "msg-1": {
      summary: true,
      groups: ["stale-group"],
      details: ["stale-detail"],
    },
  });

  const model = buildReplyActivityModel({
    messageId: "msg-1",
    replyStatus: "completed",
    entries: [
      { id: "a1", kind: "action", name: "alpha", status: "completed" },
      { id: "a2", kind: "action", name: "alpha", status: "completed" },
    ],
  });
  const groupRow = model.rows[0];
  assert.equal(isGroupExpanded(state, "msg-1", groupRow.id), false);
  assert.equal(isDetailExpanded(state, "msg-1", groupRow.members[0].id), false);

  const active = toggleGroupExpanded(state, "msg-1", groupRow.id);
  assert.equal(isGroupExpanded(active, "msg-1", groupRow.id), true);
  assert.equal(isGroupExpanded(active, "msg-1", "stale-group"), true);
});
