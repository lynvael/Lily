import { test } from "node:test";
import assert from "node:assert/strict";
import {
  draftFor,
  removeConversationDraft,
  resolveFailedSend,
  restoreConversationDraft,
  restoreFailedSendOnActivation,
  setConversationDraft,
} from "../src/stores/chatDrafts.ts";

test("drafts stay isolated per conversation", () => {
  let drafts = setConversationDraft({}, "a", "alpha");
  drafts = setConversationDraft(drafts, "b", "beta");

  assert.equal(draftFor(drafts, "a"), "alpha");
  assert.equal(draftFor(drafts, "b"), "beta");
  assert.equal(draftFor(drafts, null), "");
  assert.equal(draftFor({}, "missing"), "");
});

test("clearing a draft removes only that conversation", () => {
  const initial = { a: "alpha", b: "beta" };
  const empty = {};
  const cleared = setConversationDraft(initial, "a", "");

  assert.deepEqual(cleared, { b: "beta" });
  assert.equal(setConversationDraft(initial, "b", "beta"), initial);
  assert.equal(setConversationDraft(empty, "a", ""), empty);
  assert.deepEqual(removeConversationDraft(initial, "a"), { b: "beta" });
  assert.equal(removeConversationDraft(empty, "missing"), empty);
});

test("restoring failed text never overwrites a newer draft", () => {
  const empty = restoreConversationDraft({}, "a", "failed text");
  assert.deepEqual(empty, { a: "failed text" });

  const newer = { a: "newer draft" };
  assert.equal(restoreConversationDraft(newer, "a", "failed text"), newer);
  assert.equal(restoreConversationDraft(newer, "a", ""), newer);
});

test("activating a conversation restores a retained failure once into an empty draft", () => {
  const failedSends = {
    a: { conversationId: "a", text: "failed text", error: "boom" },
    b: { conversationId: "b", text: "other", error: "nope" },
  };
  const restored = restoreFailedSendOnActivation({}, failedSends, "a");

  assert.deepEqual(restored.drafts, { a: "failed text" });
  assert.equal(restored.failedSends.a.restored, true);
  assert.equal(restored.failedSends.b.restored, undefined);
  assert.equal(failedSends.a.restored, undefined);

  const cleared = setConversationDraft(restored.drafts, "a", "");
  const activatedAgain = restoreFailedSendOnActivation(cleared, restored.failedSends, "a");
  assert.equal(activatedAgain.drafts, cleared);
  assert.equal(activatedAgain.failedSends, restored.failedSends);
});

test("activating a conversation does not restore over a non-empty draft", () => {
  const drafts = { a: "newer draft" };
  const failedSends = {
    a: { conversationId: "a", text: "failed text", error: "boom" },
  };
  const result = restoreFailedSendOnActivation(drafts, failedSends, "a");

  assert.equal(result.drafts, drafts);
  assert.equal(result.failedSends, failedSends);
  assert.equal(result.failedSends.a.restored, undefined);
});

test("active send failure restores trimmed text into the active conversation only", () => {
  const result = resolveFailedSend({
    conversationId: "a",
    text: "failed text",
    error: "boom",
    activeConversationId: "a",
    tombstoned: false,
    drafts: { b: "other draft" },
  });

  assert.equal(result.kind, "active");
  assert.deepEqual(result.drafts, { a: "failed text", b: "other draft" });
});

test("active send failure keeps a newer draft typed meanwhile", () => {
  const drafts = { a: "newer draft" };
  const result = resolveFailedSend({
    conversationId: "a",
    text: "failed text",
    error: "boom",
    activeConversationId: "a",
    tombstoned: false,
    drafts,
  });

  assert.equal(result.kind, "active");
  assert.equal(result.drafts, drafts);
});

test("send failure after navigation retains text and leaves other drafts untouched", () => {
  const drafts = { b: "draft in b" };
  const result = resolveFailedSend({
    conversationId: "a",
    text: "failed text",
    error: "boom",
    activeConversationId: "b",
    tombstoned: false,
    drafts,
  });

  assert.equal(result.kind, "retained");
  if (result.kind !== "retained") {
    return;
  }
  assert.deepEqual(result.failedSend, {
    conversationId: "a",
    text: "failed text",
    error: "boom",
  });
  assert.equal(result.drafts, drafts);
});

test("send failure for a tombstoned conversation is discarded", () => {
  const drafts = { a: "existing" };
  const result = resolveFailedSend({
    conversationId: "a",
    text: "failed text",
    error: "boom",
    activeConversationId: "a",
    tombstoned: true,
    drafts,
  });

  assert.equal(result.kind, "tombstoned");
  assert.equal(result.drafts, drafts);
});
