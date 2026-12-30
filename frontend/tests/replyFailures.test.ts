import { test } from "node:test";
import assert from "node:assert/strict";
import { MAX_DIAGNOSTIC_CODE_POINTS } from "../src/shared/lib/uiFailure.ts";
import { recordReplyFailure } from "../src/entities/conversation/replyFailures.ts";

test("records a reply diagnostic keyed by the stable message id", () => {
  const failures = recordReplyFailure({}, "reply-1", "provider said no");
  assert.deepEqual(failures, { "reply-1": "provider said no" });
});

test("re-recording identical and empty failures keeps the same state", () => {
  const initial = recordReplyFailure({}, "reply-1", "provider said no");
  assert.equal(recordReplyFailure(initial, "reply-1", "provider said no"), initial);
  assert.equal(recordReplyFailure(initial, "", "ignored"), initial);
  assert.deepEqual(recordReplyFailure({}, "reply-1", ""), {});
  assert.deepEqual(recordReplyFailure({}, "reply-1", "Unknown error"), {});
});

test("a later failure replaces the diagnostic and a blank one clears it", () => {
  const first = recordReplyFailure({}, "reply-1", "first error");
  const second = recordReplyFailure(first, "reply-1", "second error");
  assert.equal(second["reply-1"], "second error");
  assert.equal(first["reply-1"], "first error");

  assert.deepEqual(recordReplyFailure(second, "reply-1", ""), {});
});

test("diagnostics are bounded and capped by code points", () => {
  const long = "😀".repeat(MAX_DIAGNOSTIC_CODE_POINTS + 10);
  const failures = recordReplyFailure({}, "reply-1", long);
  const diagnostic = failures["reply-1"];
  assert.ok(Array.from(diagnostic).length <= MAX_DIAGNOSTIC_CODE_POINTS);
  assert.match(diagnostic, /truncated/i);
  assert.ok(diagnostic.startsWith("😀"));
});
