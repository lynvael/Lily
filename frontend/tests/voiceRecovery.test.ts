import { test } from "node:test";
import assert from "node:assert/strict";
import type { VoiceDraft } from "../src/shared/api/backend.ts";
import {
  createChatStore,
  type ChatBackend,
} from "../src/entities/conversation/chatStoreCore.ts";
import {
  planVoiceDraftRecovery,
  type RecoveredVoiceDraft,
} from "../src/entities/conversation/chatDraft.ts";
import { recoverReadyVoiceDraft } from "../src/app/voiceDraftRecovery.ts";

function chatStore() {
  return createChatStore(() => ({} as ChatBackend));
}

function voiceDraft(overrides: Partial<VoiceDraft> = {}): VoiceDraft {
  return {
    version: 1,
    status: "recoverable",
    text: "",
    countdownMs: 0,
    autoSend: false,
    recoverable: true,
    pendingFragments: 0,
    ...overrides,
  };
}

test("recovery plan applies each draft version once and retains the error label", () => {
  assert.deepEqual(planVoiceDraftRecovery(2, null, { version: 3, text: "hello" }), {
    mergeText: "hello",
    notice: null,
  });
  assert.deepEqual(
    planVoiceDraftRecovery(2, null, {
      version: 3,
      text: "hello",
      error: " transcription failed ",
    }),
    { mergeText: "hello", notice: "transcription failed" },
  );
  assert.deepEqual(
    planVoiceDraftRecovery(2, "older notice", { version: 3, text: "hello" }),
    { mergeText: "hello", notice: "older notice" },
  );
  assert.equal(planVoiceDraftRecovery(3, null, { version: 3, text: "hello" }), null);
  assert.equal(planVoiceDraftRecovery(4, null, { version: 3, text: "hello" }), null);
});

test("duplicate snapshots and remounts merge recovered text once per version", () => {
  const store = chatStore();
  store.getState().setDraft("typed");
  const recovered: RecoveredVoiceDraft = { version: 7, text: "voice" };

  assert.equal(store.getState().applyRecoveredVoiceDraft(recovered), true);
  assert.equal(store.getState().draft, "typed voice");

  assert.equal(store.getState().applyRecoveredVoiceDraft(recovered), false);
  assert.equal(store.getState().applyRecoveredVoiceDraft({ ...recovered }), false);
  assert.equal(store.getState().draft, "typed voice");

  assert.equal(
    store.getState().applyRecoveredVoiceDraft({ version: 8, text: "again" }),
    true,
  );
  assert.equal(store.getState().draft, "typed voice again");
});

test("the generic dictation error stays visible after the recovered draft is consumed", () => {
  const store = chatStore();
  assert.equal(
    store.getState().applyRecoveredVoiceDraft({
      version: 5,
      text: "recovered",
      error: "transcription failed",
    }),
    true,
  );
  assert.equal(store.getState().draft, "recovered");
  assert.equal(store.getState().voiceRecoveryNotice, "transcription failed");

  assert.equal(
    store.getState().applyRecoveredVoiceDraft({
      version: 5,
      text: "recovered",
      error: "transcription failed",
    }),
    false,
  );
  assert.equal(store.getState().voiceRecoveryNotice, "transcription failed");

  store.getState().dismissVoiceRecoveryNotice();
  assert.equal(store.getState().voiceRecoveryNotice, null);
});

test("coordinator merges once and retries dismissal after a failed RPC", async () => {
  const store = chatStore();
  store.getState().setDraft("typed");
  const apply = (draft: RecoveredVoiceDraft) =>
    store.getState().applyRecoveredVoiceDraft(draft);
  const ready = voiceDraft({
    version: 9,
    text: "recovered",
    error: "transcription failed",
  });
  let dismissCalls = 0;
  const dismiss = async (): Promise<void> => {
    dismissCalls += 1;
    if (dismissCalls === 1) {
      throw new Error("dismiss failed");
    }
  };

  await recoverReadyVoiceDraft(ready, apply, dismiss);
  assert.equal(store.getState().draft, "typed recovered");
  assert.equal(store.getState().voiceRecoveryNotice, "transcription failed");
  assert.equal(dismissCalls, 1);

  // Remount or a duplicate ready snapshot retries only the dismissal.
  await recoverReadyVoiceDraft(ready, apply, dismiss);
  assert.equal(store.getState().draft, "typed recovered");
  assert.equal(store.getState().voiceRecoveryNotice, "transcription failed");
  assert.equal(dismissCalls, 2);

  // Pending fragments and non-recoverable drafts are not consumed.
  assert.equal(
    recoverReadyVoiceDraft(
      voiceDraft({ version: 10, text: "partial", pendingFragments: 1 }),
      apply,
      dismiss,
    ),
    null,
  );
  assert.equal(
    recoverReadyVoiceDraft(
      voiceDraft({ version: 11, status: "capturing", recoverable: false }),
      apply,
      dismiss,
    ),
    null,
  );
  assert.equal(store.getState().draft, "typed recovered");
  assert.equal(dismissCalls, 2);
});
