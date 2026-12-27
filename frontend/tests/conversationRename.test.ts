import { test } from "node:test";
import assert from "node:assert/strict";
import type { ConversationSummary } from "../src/lib/backend.ts";
import {
  MAX_CONVERSATION_TITLE_LENGTH,
  countRunes,
  validateConversationTitle,
} from "../src/lib/conversationTitle.ts";
import {
  applyConversationRename,
  reconcileConversationRenames,
} from "../src/stores/conversationRename.ts";

test("conversation titles are trimmed and must be 1..200 runes", () => {
  assert.deepEqual(validateConversationTitle("  Evening notes  "), {
    ok: true,
    title: "Evening notes",
  });

  const empty = validateConversationTitle("   ");
  assert.equal(empty.ok, false);
  if (!empty.ok) {
    assert.equal(empty.reason, "empty");
    assert.equal(empty.message, "Title cannot be empty.");
  }

  const exact = "a".repeat(MAX_CONVERSATION_TITLE_LENGTH);
  assert.equal(validateConversationTitle(exact).ok, true);
  const tooLong = validateConversationTitle("a".repeat(MAX_CONVERSATION_TITLE_LENGTH + 1));
  assert.equal(tooLong.ok, false);
  if (!tooLong.ok) {
    assert.equal(tooLong.reason, "too-long");
    assert.equal(tooLong.message, "Title must be 200 characters or fewer.");
  }
});

test("title length counts runes, not UTF-16 code units", () => {
  const emoji = "😀";
  assert.equal(countRunes(emoji), 1);
  assert.equal(emoji.length, 2);

  const exact = emoji.repeat(MAX_CONVERSATION_TITLE_LENGTH);
  assert.equal(validateConversationTitle(exact).ok, true);
  assert.equal(validateConversationTitle(emoji.repeat(MAX_CONVERSATION_TITLE_LENGTH + 1)).ok, false);
});

test("rename updates the title and updatedAt and reorders the list", () => {
  const conversations: ConversationSummary[] = [
    { id: "a", title: "Alpha", updatedAt: "2026-12-27T10:00:00.000Z" },
    { id: "b", title: "Beta", updatedAt: "2026-12-27T09:00:00.000Z" },
  ];
  const renamed = applyConversationRename(
    conversations,
    "b",
    "Renamed",
    "2026-12-27T11:00:00.000Z",
  );

  assert.deepEqual(
    renamed.map((conversation) => conversation.title),
    ["Renamed", "Alpha"],
  );
  assert.equal(renamed[0].updatedAt, "2026-12-27T11:00:00.000Z");
  assert.equal(conversations[1].title, "Beta");
  assert.equal(
    applyConversationRename(conversations, "missing", "X", "2026-12-27T12:00:00.000Z"),
    conversations,
  );
});

test("list reconciliation keeps unrelated newer updates while applying a pending rename", () => {
  const response: ConversationSummary[] = [
    { id: "a", title: "Alpha v2", updatedAt: "2026-12-27T12:00:00.000Z" },
    { id: "b", title: "Beta old", updatedAt: "2026-12-27T09:00:00.000Z" },
  ];
  const pending = new Map([
    ["b", { title: "Beta new", updatedAt: "2026-12-27T11:00:00.000Z" }],
  ]);
  const reconciled = reconcileConversationRenames(response, pending);

  assert.deepEqual(reconciled.settledIds, []);
  assert.deepEqual(
    reconciled.conversations.map((conversation) => conversation.title),
    ["Alpha v2", "Beta new"],
  );
  assert.equal(response[0].title, "Alpha v2");
  assert.equal(
    reconciled.conversations.find((conversation) => conversation.id === "a")?.title,
    "Alpha v2",
  );

  const caughtUp: ConversationSummary[] = [
    { id: "a", title: "Alpha v2", updatedAt: "2026-12-27T12:00:00.000Z" },
    { id: "b", title: "Beta new", updatedAt: "2026-12-27T11:00:00.000Z" },
  ];
  const settled = reconcileConversationRenames(caughtUp, pending);
  assert.deepEqual(settled.settledIds, ["b"]);
  assert.equal(settled.conversations, caughtUp);
});
