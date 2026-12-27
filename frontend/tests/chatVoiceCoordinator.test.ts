import { test } from "node:test";
import assert from "node:assert/strict";
import {
  createChatVoiceCoordinator,
  type VoiceNavigationSnapshot,
  type VoiceNavigationSource,
} from "../src/stores/chatVoiceCoordinator.ts";

type Deferred<T> = {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (reason: unknown) => void;
};

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function makeVoiceSource(initial: Partial<VoiceNavigationSnapshot> = {}) {
  const snapshot: VoiceNavigationSnapshot = {
    busy: false,
    micActive: false,
    micDesired: false,
    conversationId: null,
    desiredConversationId: null,
    ...initial,
  };
  const calls: string[] = [];
  let guardResult: Promise<boolean> | null = Promise.resolve(true);
  const disable = deferred<boolean>();

  const source: VoiceNavigationSource = {
    snapshot: () => {
      calls.push("snapshot");
      return { ...snapshot };
    },
    guardConversationTarget: (conversationId) => {
      calls.push(`guard:${conversationId}`);
      return guardResult;
    },
    disableMic: () => {
      calls.push("disableMic");
      return disable.promise;
    },
  };
  return {
    source,
    snapshot,
    calls,
    disable,
    setGuardResult(value: Promise<boolean> | null) {
      guardResult = value;
    },
  };
}

test("shouldSkipGuard ignores the skip while the voice store is busy", () => {
  const voices = makeVoiceSource({ busy: true });
  const coordinator = createChatVoiceCoordinator(voices.source);

  assert.equal(coordinator.shouldSkipGuard(false), false);
  assert.deepEqual(voices.calls, [], "unrequested skip does not read state");

  assert.equal(coordinator.shouldSkipGuard(true), false);
  assert.deepEqual(voices.calls, ["snapshot"]);

  voices.snapshot.busy = false;
  assert.equal(coordinator.shouldSkipGuard(true), true);
  assert.deepEqual(voices.calls, ["snapshot", "snapshot"]);
});

test("guardConversationTarget forwards the source result and errors untouched", async () => {
  const voices = makeVoiceSource();
  const coordinator = createChatVoiceCoordinator(voices.source);

  const guard = deferred<boolean>();
  voices.setGuardResult(guard.promise);
  const result = coordinator.guardConversationTarget("conv-1");
  assert.equal(result, guard.promise);
  assert.deepEqual(voices.calls, ["guard:conv-1"]);

  voices.setGuardResult(null);
  assert.equal(coordinator.guardConversationTarget("conv-2"), null);

  const failure = new Error("mic intent failed");
  const failedGuard = deferred<boolean>();
  voices.setGuardResult(failedGuard.promise);
  const rejected = coordinator.guardConversationTarget("conv-3");
  assert.ok(rejected);
  failedGuard.reject(failure);
  await assert.rejects(rejected, failure);
});

test("restoreDeletedTarget guards back to the previously active conversation", () => {
  const voices = makeVoiceSource({ micActive: true });
  const coordinator = createChatVoiceCoordinator(voices.source);
  const guard = deferred<boolean>();
  voices.setGuardResult(guard.promise);

  const restore = coordinator.restoreDeletedTarget("conv-active", "conv-deleted");

  assert.equal(restore, guard.promise);
  assert.deepEqual(voices.calls, ["snapshot", "guard:conv-active"]);
});

test("restoreDeletedTarget does nothing when the mic is off or the active conversation is deleted", () => {
  const micOff = makeVoiceSource({ micActive: false });
  const offCoordinator = createChatVoiceCoordinator(micOff.source);
  assert.equal(
    offCoordinator.restoreDeletedTarget("conv-active", "conv-deleted"),
    null,
  );
  assert.deepEqual(micOff.calls, ["snapshot"]);

  const sameTarget = makeVoiceSource({ micActive: true });
  const sameCoordinator = createChatVoiceCoordinator(sameTarget.source);
  assert.equal(
    sameCoordinator.restoreDeletedTarget("conv-1", "conv-1"),
    null,
  );
  assert.deepEqual(sameTarget.calls, ["snapshot"]);
});

test("restoreDeletedTarget turns the mic off when no conversation was active", () => {
  const voices = makeVoiceSource({ micActive: true });
  const coordinator = createChatVoiceCoordinator(voices.source);

  const restore = coordinator.restoreDeletedTarget(null, "conv-deleted");

  assert.equal(restore, voices.disable.promise);
  assert.deepEqual(voices.calls, ["snapshot", "disableMic"]);

  const micOff = makeVoiceSource({ micActive: false });
  const offCoordinator = createChatVoiceCoordinator(micOff.source);
  assert.equal(offCoordinator.restoreDeletedTarget(null, "conv-deleted"), null);
  assert.deepEqual(micOff.calls, ["snapshot"]);
});

test("disableStrayMic turns the mic off only when it targets neither active nor desired conversation", () => {
  const cases: Array<{
    name: string;
    activeAtStart: string | null;
    snapshot: Partial<VoiceNavigationSnapshot>;
    expected: boolean;
  }> = [
    {
      name: "stray from active and desired",
      activeAtStart: "conv-1",
      snapshot: { micActive: true, conversationId: "conv-2", desiredConversationId: "conv-3" },
      expected: true,
    },
    {
      name: "mic already off",
      activeAtStart: "conv-1",
      snapshot: { micActive: false, conversationId: "conv-2", desiredConversationId: "conv-3" },
      expected: false,
    },
    {
      name: "actual conversation matches",
      activeAtStart: "conv-1",
      snapshot: { micActive: true, conversationId: "conv-1", desiredConversationId: "conv-3" },
      expected: false,
    },
    {
      name: "desired conversation matches",
      activeAtStart: "conv-1",
      snapshot: { micActive: true, conversationId: "conv-2", desiredConversationId: "conv-1" },
      expected: false,
    },
    {
      name: "no active conversation and both targets empty",
      activeAtStart: null,
      snapshot: { micActive: true, conversationId: null, desiredConversationId: null },
      expected: false,
    },
    {
      name: "no active conversation and both targets set",
      activeAtStart: null,
      snapshot: { micActive: true, conversationId: "conv-2", desiredConversationId: "conv-3" },
      expected: true,
    },
    {
      name: "no active conversation and desired target empty",
      activeAtStart: null,
      snapshot: { micActive: true, conversationId: "conv-2", desiredConversationId: null },
      expected: false,
    },
  ];

  for (const entry of cases) {
    const voices = makeVoiceSource(entry.snapshot);
    const coordinator = createChatVoiceCoordinator(voices.source);

    const result = coordinator.disableStrayMic(entry.activeAtStart);

    if (entry.expected) {
      assert.equal(result, voices.disable.promise, entry.name);
      assert.deepEqual(voices.calls, ["snapshot", "disableMic"], entry.name);
    } else {
      assert.equal(result, null, entry.name);
      assert.deepEqual(voices.calls, ["snapshot"], entry.name);
    }
  }
});

test("shutdownMic turns the mic off only while it is active and keeps disable errors", async () => {
  const idle = makeVoiceSource({ micActive: false });
  const idleCoordinator = createChatVoiceCoordinator(idle.source);
  assert.equal(idleCoordinator.shutdownMic(), null);
  assert.deepEqual(idle.calls, ["snapshot"]);

  const active = makeVoiceSource({ micActive: true });
  const activeCoordinator = createChatVoiceCoordinator(active.source);
  const shutdown = activeCoordinator.shutdownMic();
  assert.equal(shutdown, active.disable.promise);
  assert.deepEqual(active.calls, ["snapshot", "disableMic"]);

  const failure = new Error("mic off failed");
  active.disable.reject(failure);
  assert.ok(shutdown);
  await assert.rejects(shutdown, failure);
});

test("each decision reads the current snapshot instead of a cached value", async () => {
  const voices = makeVoiceSource({ micActive: false });
  const coordinator = createChatVoiceCoordinator(voices.source);

  assert.equal(coordinator.shutdownMic(), null);

  voices.snapshot.micActive = true;
  voices.snapshot.conversationId = "conv-2";
  voices.snapshot.desiredConversationId = "conv-2";
  const shutdown = coordinator.shutdownMic();
  assert.equal(shutdown, voices.disable.promise);
  assert.deepEqual(voices.calls, ["snapshot", "snapshot", "disableMic"]);

  voices.disable.resolve(true);
  assert.equal(await shutdown, true);
});

test("transferConversationTarget retargets an active mic from the moved origin without disabling it", () => {
  const voices = makeVoiceSource({
    micActive: true,
    micDesired: true,
    conversationId: "conv-origin",
    desiredConversationId: "conv-origin",
  });
  const coordinator = createChatVoiceCoordinator(voices.source);
  const guard = deferred<boolean>();
  voices.setGuardResult(guard.promise);

  const transfer = coordinator.transferConversationTarget("conv-origin", "conv-dest");

  assert.equal(transfer, guard.promise);
  assert.deepEqual(voices.calls, ["snapshot", "guard:conv-dest"]);

  const alreadyTargeting = makeVoiceSource({
    micActive: true,
    micDesired: true,
    conversationId: "conv-dest",
    desiredConversationId: "conv-dest",
  });
  const alreadyCoordinator = createChatVoiceCoordinator(alreadyTargeting.source);
  assert.equal(
    alreadyCoordinator.transferConversationTarget("conv-origin", "conv-dest"),
    null,
  );
  assert.deepEqual(alreadyTargeting.calls, ["snapshot"]);
});

test("transferConversationTarget keeps a newer explicit voice target", () => {
  const voices = makeVoiceSource({
    micActive: true,
    micDesired: true,
    conversationId: "conv-origin",
    desiredConversationId: "conv-other",
  });
  const coordinator = createChatVoiceCoordinator(voices.source);

  assert.equal(
    coordinator.transferConversationTarget("conv-origin", "conv-dest"),
    null,
  );
  assert.deepEqual(voices.calls, ["snapshot"]);
});

test("transferConversationTarget never turns the mic off", () => {
  const off = makeVoiceSource({
    micActive: true,
    micDesired: false,
    conversationId: "conv-origin",
    desiredConversationId: null,
  });
  const offCoordinator = createChatVoiceCoordinator(off.source);
  assert.equal(
    offCoordinator.transferConversationTarget("conv-origin", "conv-dest"),
    null,
  );
  assert.deepEqual(off.calls, ["snapshot"]);

  const idle = makeVoiceSource({
    micActive: false,
    micDesired: false,
    conversationId: null,
    desiredConversationId: null,
  });
  const idleCoordinator = createChatVoiceCoordinator(idle.source);
  assert.equal(
    idleCoordinator.transferConversationTarget("conv-origin", "conv-dest"),
    null,
  );
  assert.deepEqual(idle.calls, ["snapshot"]);
});

test("transferConversationTarget follows a status-only mic from a null desired target", () => {
  const voices = makeVoiceSource({
    micActive: true,
    micDesired: true,
    conversationId: "conv-origin",
    desiredConversationId: null,
  });
  const coordinator = createChatVoiceCoordinator(voices.source);
  const guard = deferred<boolean>();
  voices.setGuardResult(guard.promise);

  const transfer = coordinator.transferConversationTarget("conv-origin", "conv-dest");

  assert.equal(transfer, guard.promise);
  assert.deepEqual(voices.calls, ["snapshot", "guard:conv-dest"]);
});
