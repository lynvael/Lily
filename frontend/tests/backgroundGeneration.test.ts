import { test } from "node:test";
import assert from "node:assert/strict";
import {
  applyReplyEventToGenerating,
  clearGenerating,
  describeGeneratingChange,
  isGenerating,
  markGenerating,
  showGeneratingMarker,
  transferGenerating,
} from "../src/stores/backgroundGeneration.ts";

test("reply events mark a conversation generating and terminal events clear it", () => {
  let ids: string[] = [];
  ids = applyReplyEventToGenerating(ids, {
    kind: "delta",
    conversationId: "a",
    messageId: "m1",
  });
  assert.deepEqual(ids, ["a"]);

  const same = applyReplyEventToGenerating(ids, {
    kind: "reasoning",
    conversationId: "a",
    messageId: "m1",
  });
  assert.equal(same, ids);

  ids = applyReplyEventToGenerating(ids, {
    kind: "tool",
    conversationId: "b",
    messageId: "m2",
  });
  assert.deepEqual(ids, ["a", "b"]);

  ids = applyReplyEventToGenerating(ids, {
    kind: "done",
    conversationId: "a",
    messageId: "m1",
  });
  assert.deepEqual(ids, ["b"]);

  ids = applyReplyEventToGenerating(ids, {
    kind: "failed",
    conversationId: "b",
    messageId: "",
  });
  assert.deepEqual(ids, []);
});

test("non-terminal events without a message id do not start a generation", () => {
  const ids: string[] = [];
  assert.equal(
    applyReplyEventToGenerating(ids, {
      kind: "delta",
      conversationId: "a",
      messageId: "",
    }),
    ids,
  );
});

test("mark and clear return the same array when membership is unchanged", () => {
  const ids = ["a"];
  assert.equal(markGenerating(ids, "a"), ids);
  assert.equal(markGenerating(ids, ""), ids);
  assert.equal(clearGenerating(ids, "missing"), ids);
  assert.deepEqual(clearGenerating(ids, "a"), []);
});

test("moving an exchange transfers generation only when the origin is tracked", () => {
  const ids = ["other", "origin"];
  const moved = transferGenerating(ids, "origin", "destination");
  assert.deepEqual(moved, ["other", "destination"]);
  assert.equal(isGenerating(moved, "origin"), false);
  assert.equal(isGenerating(moved, "destination"), true);

  assert.equal(transferGenerating(moved, "origin", "destination"), moved);
  const otherOnly = ["other"];
  assert.equal(transferGenerating(otherOnly, "origin", "destination"), otherOnly);
});

test("a late move does not mark the destination after the origin terminal cleared it", () => {
  const started = applyReplyEventToGenerating([], {
    kind: "delta",
    conversationId: "origin",
    messageId: "reply-1",
  });
  const terminal = applyReplyEventToGenerating(started, {
    kind: "done",
    conversationId: "origin",
    messageId: "reply-1",
  });
  assert.deepEqual(terminal, []);
  const afterLateMoveFromTerminal = transferGenerating(terminal, "origin", "destination");
  assert.equal(afterLateMoveFromTerminal, terminal);
  assert.equal(isGenerating(afterLateMoveFromTerminal, "destination"), false);
});

test("the generation marker is only shown on inactive generating conversations", () => {
  const ids = ["active", "background"];
  assert.equal(showGeneratingMarker(ids, "background", "active"), true);
  assert.equal(showGeneratingMarker(ids, "active", "active"), false);
  assert.equal(showGeneratingMarker(ids, "idle", "active"), false);
  assert.equal(showGeneratingMarker(ids, "background", null), true);
});

test("generation announcements describe only membership changes", () => {
  const titles = new Map([
    ["a", "Alpha"],
    ["b", "Beta"],
  ]);
  const titleOf = (id: string): string | undefined => titles.get(id);

  assert.equal(describeGeneratingChange(["a"], ["a"], titleOf), null);
  assert.equal(
    describeGeneratingChange([], ["a"], titleOf),
    'Generating reply in "Alpha"',
  );
  assert.equal(describeGeneratingChange(["a"], [], titleOf), 'Reply finished in "Alpha"');
  assert.equal(describeGeneratingChange([], ["missing"], titleOf), "Generating reply");
  assert.equal(describeGeneratingChange(["missing"], [], titleOf), "Reply finished");
  assert.equal(
    describeGeneratingChange([], ["a", "b"], titleOf),
    "Generating replies in 2 conversations",
  );
  assert.equal(
    describeGeneratingChange(["a", "b"], [], titleOf),
    "Replies finished in 2 conversations",
  );
  assert.equal(
    describeGeneratingChange(["a"], ["b"], titleOf),
    'Generating reply in "Beta". Reply finished in "Alpha"',
  );
});
