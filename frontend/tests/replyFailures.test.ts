import { test } from "node:test";
import assert from "node:assert/strict";
import { MAX_DIAGNOSTIC_CODE_POINTS } from "../src/lib/uiFailure.ts";
import {
  movedReplyMessageIds,
  recordReplyFailure,
  removeConversationReplyFailures,
  transferReplyFailures,
  type ReplyFailures,
} from "../src/stores/replyFailures.ts";

test("records a reply diagnostic keyed by the stable message id", () => {
  const failures = recordReplyFailure({}, "reply-1", "conv-a", "provider said no");
  assert.deepEqual(failures, {
    "reply-1": { conversationId: "conv-a", diagnostic: "provider said no" },
  });
});

test("re-recording identical and empty failures keeps the same state", () => {
  const initial = recordReplyFailure({}, "reply-1", "conv-a", "provider said no");
  assert.equal(
    recordReplyFailure(initial, "reply-1", "conv-a", "provider said no"),
    initial,
  );
  assert.equal(recordReplyFailure(initial, "", "conv-a", "ignored"), initial);
  assert.deepEqual(recordReplyFailure({}, "reply-1", "conv-a", ""), {});
  assert.deepEqual(recordReplyFailure({}, "reply-1", "conv-a", "Unknown error"), {});
});

test("a later failure replaces the diagnostic and a blank one clears it", () => {
  const first = recordReplyFailure({}, "reply-1", "conv-a", "first error");
  const second = recordReplyFailure(first, "reply-1", "conv-a", "second error");
  assert.equal(second["reply-1"].diagnostic, "second error");
  assert.equal(first["reply-1"].diagnostic, "first error");

  assert.deepEqual(recordReplyFailure(second, "reply-1", "conv-a", ""), {});
});

test("diagnostics are bounded and capped by code points", () => {
  const long = "😀".repeat(MAX_DIAGNOSTIC_CODE_POINTS + 10);
  const failures = recordReplyFailure({}, "reply-1", "conv-a", long);
  const diagnostic = failures["reply-1"].diagnostic;
  assert.ok(Array.from(diagnostic).length <= MAX_DIAGNOSTIC_CODE_POINTS);
  assert.match(diagnostic, /truncated/i);
  assert.ok(diagnostic.startsWith("😀"));
});

test("deleting or evicting a conversation removes only its diagnostics", () => {
  const failures: ReplyFailures = {
    "reply-a": { conversationId: "conv-a", diagnostic: "a" },
    "reply-b": { conversationId: "conv-b", diagnostic: "b" },
    "reply-a2": { conversationId: "conv-a", diagnostic: "a2" },
  };
  const next = removeConversationReplyFailures(failures, "conv-a");
  assert.deepEqual(next, {
    "reply-b": { conversationId: "conv-b", diagnostic: "b" },
  });
  assert.equal(removeConversationReplyFailures(next, "missing"), next);
  assert.deepEqual(failures["reply-a"].conversationId, "conv-a");
});

test("an exchange move transfers moved diagnostics and keeps surviving origin ones", () => {
  const failures: ReplyFailures = {
    "reply-moved": { conversationId: "origin", diagnostic: "moved" },
    "reply-earlier": { conversationId: "origin", diagnostic: "earlier" },
    "reply-other": { conversationId: "other", diagnostic: "other" },
  };
  const moved = transferReplyFailures(failures, {
    originId: "origin",
    destinationId: "dest",
    movedMessageIds: new Set(["reply-moved"]),
    originDeleted: false,
  });
  assert.deepEqual(moved, {
    "reply-moved": { conversationId: "dest", diagnostic: "moved" },
    "reply-earlier": { conversationId: "origin", diagnostic: "earlier" },
    "reply-other": { conversationId: "other", diagnostic: "other" },
  });
  assert.deepEqual(transferReplyFailures(failures, {
    originId: "origin",
    destinationId: "dest",
    movedMessageIds: new Set(["reply-moved"]),
    originDeleted: true,
  }), {
    "reply-moved": { conversationId: "dest", diagnostic: "moved" },
    "reply-other": { conversationId: "other", diagnostic: "other" },
  });
});

test("a deleted origin or a no-op move keeps references when nothing changes", () => {
  const failures: ReplyFailures = {
    "reply-other": { conversationId: "other", diagnostic: "other" },
  };
  assert.equal(
    transferReplyFailures(failures, {
      originId: "origin",
      destinationId: "dest",
      movedMessageIds: new Set(),
      originDeleted: true,
    }),
    failures,
  );
  const withOrigin: ReplyFailures = {
    "reply-1": { conversationId: "origin", diagnostic: "oops" },
  };
  assert.equal(
    transferReplyFailures(withOrigin, {
      originId: "origin",
      destinationId: "dest",
      movedMessageIds: new Set(),
      originDeleted: false,
    }),
    withOrigin,
  );
  assert.equal(
    transferReplyFailures(withOrigin, {
      originId: "origin",
      destinationId: "origin",
      movedMessageIds: new Set(["reply-1"]),
      originDeleted: true,
    }),
    withOrigin,
  );
  assert.equal(
    transferReplyFailures(withOrigin, {
      originId: "",
      destinationId: "dest",
      movedMessageIds: new Set(["reply-1"]),
      originDeleted: true,
    }),
    withOrigin,
  );
});

test("exchange-move message ids combine reply, user and snapshot ids", () => {
  assert.deepEqual(
    movedReplyMessageIds({
      messageId: "reply-1",
      userMessageIds: ["user-1", ""],
      messages: [{ id: "user-1" }, { id: "tool-card-1" }],
    }),
    ["reply-1", "user-1", "tool-card-1"],
  );
  assert.deepEqual(movedReplyMessageIds({}), []);
});
