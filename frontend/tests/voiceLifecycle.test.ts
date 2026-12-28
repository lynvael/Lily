import { test } from "node:test";
import assert from "node:assert/strict";
import type { VoiceInterruptionEvent, VoiceStatus } from "../src/lib/backend.ts";
import {
  autoDisableClearsDesired,
  intentDirection,
  interruptionAfterStateEvent,
  reconcileDesiredToActual,
  resolveAppliedMicAck,
  resolveRejectedMicAck,
  statusErrorPatch,
  statusResponseDisposition,
  statusSuccessPatch,
  type AppliedMicAckInput,
} from "../src/stores/voiceLifecycle.ts";

function ackInput(overrides: Partial<AppliedMicAckInput> = {}): AppliedMicAckInput {
  return {
    sequence: 2,
    currentSequence: 2,
    desired: true,
    target: "conv-1",
    issuedEventVersion: 5,
    eventVersion: 5,
    micEnabled: false,
    conversationId: null,
    micDesired: true,
    desiredConversationId: "conv-1",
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
    patch: { micEnabled: true, conversationId: "conv-1" },
  });
});

test("applied enable ack does not override a matching state event", () => {
  const result = resolveAppliedMicAck(
    ackInput({
      eventVersion: 6,
      micEnabled: true,
      conversationId: "conv-1",
    }),
  );
  assert.deepEqual(result, { stale: false, applied: true, patch: {} });
});

test("late enable ack never overrides a newer capture failure or auto-disable", () => {
  const result = resolveAppliedMicAck(
    ackInput({
      eventVersion: 6,
      micEnabled: false,
      conversationId: "conv-1",
    }),
  );
  assert.deepEqual(result, {
    stale: false,
    applied: false,
    patch: { micDesired: false, desiredConversationId: null },
  });
  assert.equal("micEnabled" in result.patch, false);
});

test("applied enable ack reconciles to a newer authoritative target", () => {
  const result = resolveAppliedMicAck(
    ackInput({
      eventVersion: 6,
      micEnabled: true,
      conversationId: "conv-2",
    }),
  );
  assert.deepEqual(result, {
    stale: false,
    applied: false,
    patch: { micDesired: true, desiredConversationId: "conv-2" },
  });
});

test("applied disable ack confirms off after unrelated state transitions", () => {
  const result = resolveAppliedMicAck(
    ackInput({
      desired: false,
      target: "",
      eventVersion: 6,
      micEnabled: true,
      conversationId: "conv-1",
      micDesired: false,
      desiredConversationId: null,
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
      target: "",
      eventVersion: 6,
      micEnabled: false,
      conversationId: "conv-1",
      micDesired: false,
      desiredConversationId: null,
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
    conversationId: "conv-1",
  });
  assert.deepEqual(rejected, { stale: true, patch: {} });
});

test("canceling a connecting enable lets the higher-sequence off ack confirm", () => {
  const canceledEnable = resolveAppliedMicAck(
    ackInput({ sequence: 1, currentSequence: 2 }),
  );
  assert.equal(canceledEnable.stale, true);

  const offAck = resolveAppliedMicAck(
    ackInput({
      sequence: 2,
      currentSequence: 2,
      desired: false,
      target: "",
      micEnabled: false,
      conversationId: null,
      micDesired: false,
      desiredConversationId: null,
    }),
  );
  assert.deepEqual(offAck, {
    stale: false,
    applied: true,
    patch: {},
  });
});

test("false and error acks reconcile desired state to actual state", () => {
  const cases: Array<{
    name: string;
    input: { micEnabled: boolean; conversationId: string | null };
    expected: { micDesired: boolean; desiredConversationId: string | null };
  }> = [
    {
      name: "actual on with conversation",
      input: { micEnabled: true, conversationId: "conv-1" },
      expected: { micDesired: true, desiredConversationId: "conv-1" },
    },
    {
      name: "actual on without conversation",
      input: { micEnabled: true, conversationId: null },
      expected: { micDesired: false, desiredConversationId: null },
    },
    {
      name: "actual off with conversation",
      input: { micEnabled: false, conversationId: "conv-1" },
      expected: { micDesired: false, desiredConversationId: null },
    },
    {
      name: "actual off without conversation",
      input: { micEnabled: false, conversationId: null },
      expected: { micDesired: false, desiredConversationId: null },
    },
  ];

  for (const entry of cases) {
    const rejected = resolveRejectedMicAck({
      sequence: 3,
      currentSequence: 3,
      ...entry.input,
    });
    assert.deepEqual(rejected, { stale: false, patch: entry.expected }, entry.name);
    assert.deepEqual(reconcileDesiredToActual(entry.input), entry.expected, entry.name);
  }
});

test("backend auto-disable clears desired unless a newer enable is pending", () => {
  const cases: Array<{
    name: string;
    micDesired: boolean;
    eventMicEnabled: boolean;
    pendingIntentDirection: "enable" | "disable" | null;
    expected: boolean;
  }> = [
    {
      name: "revocation without pending intent",
      micDesired: true,
      eventMicEnabled: false,
      pendingIntentDirection: null,
      expected: true,
    },
    {
      name: "revocation while disable is pending",
      micDesired: true,
      eventMicEnabled: false,
      pendingIntentDirection: "disable",
      expected: true,
    },
    {
      name: "newer pending enable keeps desired",
      micDesired: true,
      eventMicEnabled: false,
      pendingIntentDirection: "enable",
      expected: false,
    },
    {
      name: "already desired off",
      micDesired: false,
      eventMicEnabled: false,
      pendingIntentDirection: null,
      expected: false,
    },
    {
      name: "mic still enabled",
      micDesired: true,
      eventMicEnabled: true,
      pendingIntentDirection: null,
      expected: false,
    },
  ];

  for (const entry of cases) {
    assert.equal(
      autoDisableClearsDesired({
        micDesired: entry.micDesired,
        eventMicEnabled: entry.eventMicEnabled,
        pendingIntentDirection: entry.pendingIntentDirection,
      }),
      entry.expected,
      entry.name,
    );
  }
});

test("interruption outcome clears on idle/listening/new capture and survives active states", () => {
  const interruption: VoiceInterruptionEvent = {
    sessionId: "vs-1",
    conversationId: "conv-1",
    decision: "yield",
    transcript: "wait",
  };
  const cleared = ["idle", "listening", "capturing", "transcribing"] as const;
  for (const state of cleared) {
    assert.equal(interruptionAfterStateEvent(interruption, state), null, state);
  }
  const kept = ["arbitrating", "thinking", "speaking"] as const;
  for (const state of kept) {
    assert.equal(interruptionAfterStateEvent(interruption, state), interruption, state);
  }
  assert.equal(interruptionAfterStateEvent(null, "speaking"), null);
});

test("status response fencing prefers superseded requests and marks revision races stale", () => {
  const cases: Array<{
    name: string;
    input: {
      requestSequence: number;
      currentRequestSequence: number;
      startRevision: number;
      currentRevision: number;
    };
    expected: "apply" | "stale" | "superseded";
  }> = [
    {
      name: "current request and revision applies",
      input: {
        requestSequence: 2,
        currentRequestSequence: 2,
        startRevision: 4,
        currentRevision: 4,
      },
      expected: "apply",
    },
    {
      name: "old request is superseded",
      input: {
        requestSequence: 1,
        currentRequestSequence: 2,
        startRevision: 4,
        currentRevision: 4,
      },
      expected: "superseded",
    },
    {
      name: "state event or intent revision makes request stale",
      input: {
        requestSequence: 2,
        currentRequestSequence: 2,
        startRevision: 4,
        currentRevision: 5,
      },
      expected: "stale",
    },
    {
      name: "superseded wins over stale",
      input: {
        requestSequence: 1,
        currentRequestSequence: 2,
        startRevision: 4,
        currentRevision: 5,
      },
      expected: "superseded",
    },
  ];

  for (const entry of cases) {
    assert.equal(statusResponseDisposition(entry.input), entry.expected, entry.name);
  }
});

test("status success patch recovers conversation and playback identity", () => {
  const enabled: VoiceStatus = {
    state: "speaking",
    available: true,
    micEnabled: true,
    conversationId: "conv-1",
    playbackMessageId: "msg-1",
    volume: 0.5,
  };
  assert.deepEqual(statusSuccessPatch(enabled), {
    state: "speaking",
    available: true,
    micEnabled: true,
    micDesired: true,
    conversationId: "conv-1",
    desiredConversationId: "conv-1",
    playbackMessageId: "msg-1",
    loading: false,
    statusLoaded: true,
    statusError: null,
    error: null,
  });

  const off: VoiceStatus = {
    state: "idle",
    available: false,
    micEnabled: false,
    conversationId: "conv-1",
    playbackMessageId: "",
    volume: 1,
  };
  assert.deepEqual(statusSuccessPatch(off), {
    state: "idle",
    available: false,
    micEnabled: false,
    micDesired: false,
    conversationId: "conv-1",
    desiredConversationId: null,
    playbackMessageId: null,
    loading: false,
    statusLoaded: true,
    statusError: null,
    error: null,
  });

  const empty: VoiceStatus = {
    state: "idle",
    available: true,
    micEnabled: true,
    conversationId: "",
    playbackMessageId: "",
    volume: 1,
  };
  const emptyPatch = statusSuccessPatch(empty);
  assert.equal(emptyPatch.conversationId, null);
  assert.equal(emptyPatch.desiredConversationId, null);
});

test("status error patch ends loading and records the status error", () => {
  assert.deepEqual(statusErrorPatch("status down"), {
    loading: false,
    statusLoaded: true,
    available: false,
    statusError: "status down",
    error: null,
  });
});
