import { test } from "node:test";
import assert from "node:assert/strict";
import type {
  VoiceDraft,
  VoiceInterruptionEvent,
  VoiceStatus,
} from "../src/shared/api/backend.ts";
import {
  applyDraftEvent,
  applyDraftSnapshot,
  autoDisableClearsDesired,
  decisionReconcilesHistory,
  hasVisibleVoiceDraft,
  idleVoiceDraft,
  intentDirection,
  interruptionAfterStateEvent,
  micLevelEventPatch,
  nextDraftCountdownTotalMs,
  normalizeMicInputDbfs,
  reconcileDesiredToActual,
  resolveAppliedMicAck,
  resolveRejectedMicAck,
  statusErrorPatch,
  statusResponseDisposition,
  statusSuccessPatch,
  type AppliedMicAckInput,
} from "../src/entities/voice/voiceLifecycle.ts";

function draft(overrides: Partial<VoiceDraft> = {}): VoiceDraft {
  return {
    version: 1,
    status: "capturing",
    text: "",
    countdownMs: 2500,
    autoSend: true,
    recoverable: false,
    pendingFragments: 0,
    ...overrides,
  };
}

function ackInput(overrides: Partial<AppliedMicAckInput> = {}): AppliedMicAckInput {
  return {
    sequence: 2,
    currentSequence: 2,
    desired: true,
    issuedEventVersion: 5,
    eventVersion: 5,
    micEnabled: false,
    micDesired: true,
    ...overrides,
  };
}

test("intentDirection maps the desired state to the pending direction", () => {
  assert.equal(intentDirection(true), "enable");
  assert.equal(intentDirection(false), "disable");
});

test("applied enable ack confirms when no state event arrived since issue", () => {
  assert.deepEqual(resolveAppliedMicAck(ackInput()), {
    stale: false,
    applied: true,
    patch: { micEnabled: true },
  });
});

test("applied enable ack does not override a matching state event", () => {
  const result = resolveAppliedMicAck(
    ackInput({ eventVersion: 6, micEnabled: true }),
  );
  assert.deepEqual(result, { stale: false, applied: true, patch: {} });
});

test("late enable ack never overrides a newer capture failure or auto-disable", () => {
  const result = resolveAppliedMicAck(
    ackInput({ eventVersion: 6, micEnabled: false }),
  );
  assert.deepEqual(result, {
    stale: false,
    applied: false,
    patch: { micDesired: false },
  });
  assert.equal("micEnabled" in result.patch, false);
});

test("applied disable ack confirms off after unrelated state transitions", () => {
  const result = resolveAppliedMicAck(
    ackInput({
      desired: false,
      eventVersion: 6,
      micEnabled: true,
      micDesired: false,
    }),
  );
  assert.deepEqual(result, {
    stale: false,
    applied: true,
    patch: { micEnabled: false },
  });

  const alreadyOff = resolveAppliedMicAck(
    ackInput({
      desired: false,
      eventVersion: 6,
      micEnabled: false,
      micDesired: false,
    }),
  );
  assert.deepEqual(alreadyOff, { stale: false, applied: true, patch: {} });
});

test("superseded or stale acks are ignored without touching state", () => {
  const stale = resolveAppliedMicAck(ackInput({ sequence: 1, currentSequence: 2 }));
  assert.deepEqual(stale, { stale: true, applied: false, patch: {} });

  const rejected = resolveRejectedMicAck({
    sequence: 1,
    currentSequence: 2,
    micEnabled: true,
  });
  assert.deepEqual(rejected, { stale: true, patch: {} });
});

test("rejected ack reconciles desired to actual microphone state", () => {
  assert.deepEqual(
    resolveRejectedMicAck({ sequence: 2, currentSequence: 2, micEnabled: true }),
    { stale: false, patch: { micDesired: true } },
  );
  assert.deepEqual(
    resolveRejectedMicAck({ sequence: 2, currentSequence: 2, micEnabled: false }),
    { stale: false, patch: { micDesired: false } },
  );
  assert.deepEqual(reconcileDesiredToActual({ micEnabled: true }), { micDesired: true });
  assert.deepEqual(reconcileDesiredToActual({ micEnabled: false }), { micDesired: false });
});

test("auto-disable clears desired on a newer off state unless an enable is pending", () => {
  assert.equal(
    autoDisableClearsDesired({
      micDesired: true,
      eventMicEnabled: false,
      pendingIntentDirection: null,
    }),
    true,
  );
  assert.equal(
    autoDisableClearsDesired({
      micDesired: true,
      eventMicEnabled: false,
      pendingIntentDirection: "enable",
    }),
    false,
  );
  assert.equal(
    autoDisableClearsDesired({
      micDesired: true,
      eventMicEnabled: true,
      pendingIntentDirection: null,
    }),
    false,
  );
  assert.equal(
    autoDisableClearsDesired({
      micDesired: false,
      eventMicEnabled: false,
      pendingIntentDirection: null,
    }),
    false,
  );
});

test("unavailable voice status keeps playback identity for Stop playback", () => {
  const patch = statusSuccessPatch({
    state: "speaking",
    available: false,
    micEnabled: false,
    playbackMessageId: "msg-1",
    volume: 0.8,
    draft: idleVoiceDraft(),
  });
  assert.equal(patch.available, false);
  assert.equal(patch.micEnabled, false);
  assert.equal(patch.micDesired, false);
  assert.equal(patch.playbackMessageId, "msg-1");
  assert.deepEqual(patch.draft, idleVoiceDraft());

  const errorPatch = statusErrorPatch("microphone unavailable");
  assert.equal(errorPatch.available, false);
  assert.equal(Object.hasOwn(errorPatch, "playbackMessageId"), false);
});

test("only silence interruptions reconcile committed history", () => {
  assert.equal(decisionReconcilesHistory("silence"), true);
  assert.equal(decisionReconcilesHistory("yield"), false);
  assert.equal(decisionReconcilesHistory("continue"), false);
  assert.equal(decisionReconcilesHistory("retort"), false);
});

test("mic level events keep literal 0 dBFS and clear missing input data", () => {
  assert.equal(normalizeMicInputDbfs(0), 0);
  assert.equal(normalizeMicInputDbfs(undefined), null);
  assert.equal(normalizeMicInputDbfs(Number.NaN), null);
  assert.equal(normalizeMicInputDbfs(-120), -80);
  assert.equal(normalizeMicInputDbfs(12), 0);

  assert.deepEqual(micLevelEventPatch({ level: 0.5, inputDbfs: 0, processed: true }), {
    micLevel: 0.5,
    micInputDbfs: 0,
    micProcessed: true,
    monitorError: null,
  });

  assert.deepEqual(micLevelEventPatch({ level: 0.25 }), {
    micLevel: 0.25,
    micInputDbfs: null,
    micProcessed: null,
    monitorError: null,
  });

  assert.deepEqual(micLevelEventPatch({ level: 0.3, inputDbfs: -35, processed: false }), {
    micLevel: 0.3,
    micInputDbfs: -35,
    micProcessed: false,
    monitorError: null,
  });
});

test("mic level errors clear input data instead of reporting 0 dBFS", () => {
  assert.deepEqual(micLevelEventPatch({ level: 0.5, inputDbfs: -20, error: "closed" }), {
    micLevel: 0,
    micInputDbfs: null,
    micProcessed: null,
    monitorError: "closed",
  });
});

test("status fence ignores superseded or stale status responses", () => {
  const input = {
    requestSequence: 2,
    currentRequestSequence: 2,
    startRevision: 4,
    currentRevision: 4,
  };
  assert.equal(statusResponseDisposition(input), "apply");
  assert.equal(
    statusResponseDisposition({ ...input, currentRequestSequence: 3 }),
    "superseded",
  );
  assert.equal(statusResponseDisposition({ ...input, currentRevision: 5 }), "stale");
});

test("status patches recover target-free voice state and playback identity", () => {
  const status: VoiceStatus = {
    state: "speaking",
    available: true,
    micEnabled: true,
    playbackMessageId: "msg-1",
    volume: 0.8,
    draft: draft({ version: 4, status: "transcribing", countdownMs: 0 }),
  };
  assert.equal(
    interruptionAfterStateEvent(
      { sessionId: "s", decision: "retort", transcript: "hey" } as VoiceInterruptionEvent,
      "speaking",
    ) !== null,
    true,
  );
  assert.equal(
    interruptionAfterStateEvent(
      { sessionId: "s", decision: "retort", transcript: "hey" } as VoiceInterruptionEvent,
      "listening",
    ),
    null,
  );
  const patch = statusSuccessPatch(status);
  assert.equal(patch.state, "speaking");
  assert.equal(patch.available, true);
  assert.equal(patch.micEnabled, true);
  assert.equal(patch.micDesired, true);
  assert.equal(patch.playbackMessageId, "msg-1");
  assert.equal(patch.draft.version, 4);
  assert.equal("conversationId" in patch, false);
  assert.equal("desiredConversationId" in patch, false);

  const off = statusSuccessPatch({
    state: "idle",
    available: true,
    micEnabled: false,
    playbackMessageId: "",
    volume: 0.8,
    draft: idleVoiceDraft(),
  });
  assert.equal(off.micDesired, false);
  assert.equal(off.playbackMessageId, null);

  assert.deepEqual(statusErrorPatch("status down"), {
    loading: false,
    statusLoaded: true,
    available: false,
    statusError: "status down",
    error: null,
  });
});

test("voice draft events ignore stale or duplicate versions", () => {
  const next = draft({ version: 5, text: "hello" });
  assert.deepEqual(applyDraftEvent(4, next), next);
  assert.equal(applyDraftEvent(5, next), null);
  assert.equal(applyDraftEvent(6, next), null);
  assert.equal(applyDraftEvent(0, idleVoiceDraft(0)), null);
});

test("voice draft snapshots apply equal versions and never clobber newer events", () => {
  const snapshot = draft({ version: 5, status: "recoverable", recoverable: true });
  assert.deepEqual(applyDraftSnapshot(5, snapshot), snapshot);
  assert.deepEqual(applyDraftSnapshot(4, snapshot), snapshot);
  assert.equal(applyDraftSnapshot(6, snapshot), null);
  assert.deepEqual(applyDraftSnapshot(0, idleVoiceDraft(0)), idleVoiceDraft(0));
});

test("only non-idle drafts are visible", () => {
  assert.equal(hasVisibleVoiceDraft(idleVoiceDraft(2)), false);
  assert.equal(hasVisibleVoiceDraft(draft({ status: "capturing" })), true);
  assert.equal(hasVisibleVoiceDraft(draft({ status: "transcribing" })), true);
  assert.equal(
    hasVisibleVoiceDraft(draft({ status: "recoverable", recoverable: true })),
    true,
  );
});

test("countdown total follows the draft's frozen send pause", () => {
  const idle = idleVoiceDraft();
  const capturing = draft({ version: 1, countdownMs: 2500 });
  assert.equal(nextDraftCountdownTotalMs(idle, capturing, 0), 2500);
  // Decreasing countdown keeps the frozen total.
  const later = draft({ version: 2, countdownMs: 1200 });
  assert.equal(nextDraftCountdownTotalMs(capturing, later, 2500), 2500);
  // Renewed speech resets to the same frozen total.
  const resumed = draft({ version: 3, countdownMs: 2500 });
  assert.equal(nextDraftCountdownTotalMs(later, resumed, 2500), 2500);
  // Transcribing keeps the total for pending STT display.
  const transcribing = draft({
    version: 4,
    status: "transcribing",
    countdownMs: 0,
    pendingFragments: 1,
  });
  assert.equal(nextDraftCountdownTotalMs(later, transcribing, 2500), 2500);
  // A new draft after idle or a recoverable draft takes its own frozen total.
  const newDraft = draft({ version: 5, countdownMs: 900 });
  assert.equal(nextDraftCountdownTotalMs(idle, newDraft, 2500), 900);
  const recoverable = draft({
    version: 6,
    status: "recoverable",
    recoverable: true,
    countdownMs: 0,
  });
  assert.equal(nextDraftCountdownTotalMs(later, recoverable, 2500), 0);
  assert.equal(nextDraftCountdownTotalMs(recoverable, newDraft, 0), 900);
});

test("mid-draft snapshots leave the total unobserved until a full countdown appears", () => {
  const idle = idleVoiceDraft();
  const midDraft = draft({ version: 2, countdownMs: 1200 });
  assert.equal(nextDraftCountdownTotalMs(idle, midDraft, 0, true), 0);
  // Decreasing events without an observed total keep it unknown.
  const later = draft({ version: 3, countdownMs: 900 });
  assert.equal(nextDraftCountdownTotalMs(midDraft, later, 0), 0);
  // A snapshot of the same draft preserves an already observed frozen total.
  assert.equal(nextDraftCountdownTotalMs(later, midDraft, 2500, true), 2500);
  // Renewed speech resets the countdown to the frozen total and reveals it.
  const resumed = draft({ version: 4, countdownMs: 2500 });
  assert.equal(nextDraftCountdownTotalMs(later, resumed, 0), 2500);
  assert.equal(nextDraftCountdownTotalMs(resumed, later, 2500), 2500);
});
