import { test } from "node:test";
import assert from "node:assert/strict";
import type { Backend, Settings } from "../src/shared/api/backend.ts";
import { createSettingsStore } from "../src/entities/settings/settingsStoreCore.ts";

function baseSettings(overrides: Partial<Settings> = {}): Settings {
  return {
    defaultModel: {
      llmProfileId: "",
      systemPrompt: "",
      params: {
        temperature: 0.7,
        topP: 1,
        topK: 0,
        maxTokens: 2048,
        presencePenalty: 0,
        frequencyPenalty: 0,
        stop: [],
        seed: null,
      },
    },
    sttProfile: "",
    ttsProfile: "",
    arbiterProfileId: "",
    arbiterSystemPrompt: "",
    arbiterDefaultPrompt: "",
    arbiterRetortPrompt: "",
    arbiterRetortDefaultPrompt: "",
    playbackVolume: 1,
    ttsVoice: "",
    bargeIn: true,
    noiseSuppression: true,
    noiseSuppressionDb: 15,
    micSensitivityDb: -50,
    fragmentSilenceMs: 200,
    sendSilenceMs: 2500,
    ttsPhraseLimitRunes: 120,
    preserveThinking: true,
    microphoneEnabled: true,
    lilyVoiceEnabled: true,
    audioInputDevice: "",
    audioOutputDevice: "",
    ...overrides,
  };
}

function deferred() {
  let resolve!: () => void;
  const promise = new Promise<void>((res) => {
    resolve = res;
  });
  return { promise, resolve };
}

function tick(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

type GateMethod = "ttsVoice" | "fragment" | "send";

class FakeSettingsBackend {
  settings: Settings;
  calls: Array<[string, string | number]> = [];
  private gates = new Map<
    GateMethod,
    { promise: Promise<void>; entered: Promise<void>; markEntered: () => void }
  >();

  constructor(settings: Settings) {
    this.settings = structuredClone(settings);
  }

  hold(method: GateMethod): { release: () => void; entered: Promise<void> } {
    const gate = deferred();
    let markEntered!: () => void;
    const entered = new Promise<void>((resolve) => {
      markEntered = resolve;
    });
    this.gates.set(method, { promise: gate.promise, entered, markEntered });
    return { release: gate.resolve, entered };
  }

  holdTTS(): { release: () => void; entered: Promise<void> } {
    return this.hold("ttsVoice");
  }

  private failNextCalls = new Set<GateMethod>();

  failNext(method: GateMethod): void {
    this.failNextCalls.add(method);
  }

  private async passGate(method: GateMethod): Promise<void> {
    const gate = this.gates.get(method);
    if (gate) {
      gate.markEntered();
      await gate.promise;
    }
    if (this.failNextCalls.delete(method)) {
      throw new Error(`${method} failed once`);
    }
  }

  async getSettings(): Promise<Settings> {
    return structuredClone(this.settings);
  }

  async updateTTSVoice(voice: string): Promise<void> {
    this.calls.push(["ttsVoice", voice]);
    await this.passGate("ttsVoice");
    this.settings = { ...this.settings, ttsVoice: voice };
  }

  async updateFragmentSilenceMs(ms: number): Promise<void> {
    this.calls.push(["fragment", ms]);
    await this.passGate("fragment");
    if (
      !Number.isSafeInteger(ms) ||
      ms < 1 ||
      ms > 10000 ||
      ms > this.settings.sendSilenceMs
    ) {
      throw new Error("fragment silence rejected against committed send silence");
    }
    this.settings = { ...this.settings, fragmentSilenceMs: ms };
  }

  async updateSendSilenceMs(ms: number): Promise<void> {
    this.calls.push(["send", ms]);
    await this.passGate("send");
    if (
      !Number.isSafeInteger(ms) ||
      ms < 1 ||
      ms > 60000 ||
      ms < this.settings.fragmentSilenceMs
    ) {
      throw new Error("send silence rejected against committed fragment silence");
    }
    this.settings = { ...this.settings, sendSilenceMs: ms };
  }
}

async function loadedStore(settings: Settings) {
  const backend = new FakeSettingsBackend(settings);
  const store = createSettingsStore(() => backend as unknown as Backend);
  await store.getState().load();
  assert.equal(store.getState().settings?.fragmentSilenceMs, settings.fragmentSilenceMs);
  assert.equal(store.getState().settings?.sendSilenceMs, settings.sendSilenceMs);
  return { backend, store };
}

test("raising both pauses stays ordered while another flush is in flight", async () => {
  const { backend, store } = await loadedStore(baseSettings());
  const gate = backend.holdTTS();
  store.getState().updateTTSVoice("slow");
  const slowFlush = store.getState().flushPending();
  await gate.entered;

  await store.getState().persistDictationDelays(3000, 4000);
  let firstOrderedDone = false;
  const firstOrdered = store.getState().flushPending().then(() => {
    firstOrderedDone = true;
  });
  await tick();
  assert.equal(firstOrderedDone, false, "flushPending must wait for the in-flight flush");

  gate.release();
  await slowFlush;
  await firstOrdered;
  assert.equal(firstOrderedDone, true);

  assert.equal(store.getState().settings?.fragmentSilenceMs, 3000);
  assert.equal(store.getState().settings?.sendSilenceMs, 4000);
  assert.equal(store.getState().writeFailed, false);
  assert.deepEqual(backend.calls, [
    ["ttsVoice", "slow"],
    ["send", 4000],
    ["fragment", 3000],
  ]);
});

test("lowering both pauses stays ordered while another flush is in flight", async () => {
  const { backend, store } = await loadedStore(
    baseSettings({ fragmentSilenceMs: 3000, sendSilenceMs: 4000 }),
  );
  const gate = backend.holdTTS();
  store.getState().updateTTSVoice("slow");
  const slowFlush = store.getState().flushPending();
  await gate.entered;

  await store.getState().persistDictationDelays(500, 1000);
  let firstOrderedDone = false;
  const firstOrdered = store.getState().flushPending().then(() => {
    firstOrderedDone = true;
  });
  await tick();
  assert.equal(firstOrderedDone, false, "flushPending must wait for the in-flight flush");

  gate.release();
  await slowFlush;
  await firstOrdered;
  assert.equal(firstOrderedDone, true);

  assert.equal(store.getState().settings?.fragmentSilenceMs, 500);
  assert.equal(store.getState().settings?.sendSilenceMs, 1000);
  assert.equal(store.getState().writeFailed, false);
  assert.deepEqual(backend.calls, [
    ["ttsVoice", "slow"],
    ["fragment", 500],
    ["send", 1000],
  ]);
});

test("debounced reverts of either pause override stale queued values", async () => {
  const { backend, store } = await loadedStore(baseSettings());

  await store.getState().persistDictationDelays(200, 3100);
  await store.getState().persistDictationDelays(200, 2500);
  await store.getState().flushPending();
  assert.equal(backend.settings.sendSilenceMs, 2500);
  assert.equal(backend.settings.fragmentSilenceMs, 200);
  assert.equal(
    backend.calls.some(([field, value]) => field === "send" && value === 3100),
    false,
  );

  backend.calls.length = 0;
  await store.getState().persistDictationDelays(300, 2500);
  await store.getState().persistDictationDelays(200, 2500);
  await store.getState().flushPending();
  assert.equal(backend.settings.fragmentSilenceMs, 200);
  assert.equal(backend.settings.sendSilenceMs, 2500);
  assert.equal(
    backend.calls.some(([field, value]) => field === "fragment" && value === 300),
    false,
  );
});

test("in-flight reverts of either pause override the active flush", async () => {
  const sendCase = await loadedStore(baseSettings());
  const sendGate = sendCase.backend.hold("send");
  const sendFirst = sendCase.store.getState().persistDictationDelays(200, 3100);
  const sendFlush = sendCase.store.getState().flushPending();
  await sendGate.entered;
  await sendCase.store.getState().persistDictationDelays(200, 2500);
  sendGate.release();
  await sendFirst;
  await sendFlush;
  await sendCase.store.getState().flushPending();
  assert.equal(sendCase.backend.settings.sendSilenceMs, 2500);
  assert.deepEqual(
    sendCase.backend.calls.filter(([field]) => field === "send"),
    [
      ["send", 3100],
      ["send", 2500],
    ],
  );

  const fragmentCase = await loadedStore(baseSettings());
  const fragmentGate = fragmentCase.backend.hold("fragment");
  const fragmentFirst = fragmentCase.store
    .getState()
    .persistDictationDelays(300, 2500);
  const fragmentFlush = fragmentCase.store.getState().flushPending();
  await fragmentGate.entered;
  await fragmentCase.store.getState().persistDictationDelays(200, 2500);
  fragmentGate.release();
  await fragmentFirst;
  await fragmentFlush;
  await fragmentCase.store.getState().flushPending();
  assert.equal(fragmentCase.backend.settings.fragmentSilenceMs, 200);
  assert.deepEqual(
    fragmentCase.backend.calls.filter(([field]) => field === "fragment"),
    [
      ["fragment", 300],
      ["fragment", 200],
    ],
  );
});

test("a revert during a crossing flush wins with the latest valid pair", async () => {
  const { backend, store } = await loadedStore(baseSettings());
  const gate = backend.hold("send");
  await store.getState().persistDictationDelays(3000, 4000);
  const crossingFlush = store.getState().flushPending();
  await gate.entered;
  await store.getState().persistDictationDelays(200, 2500);
  const revertFlush = store.getState().flushPending();
  gate.release();
  await crossingFlush;
  await revertFlush;

  assert.equal(backend.settings.fragmentSilenceMs, 200);
  assert.equal(backend.settings.sendSilenceMs, 2500);
  assert.equal(store.getState().writeFailed, false);
  assert.deepEqual(
    backend.calls.filter(([field]) => field === "send"),
    [
      ["send", 4000],
      ["send", 2500],
    ],
  );
  assert.deepEqual(
    backend.calls.filter(([field]) => field === "fragment"),
    [
      ["fragment", 3000],
      ["fragment", 200],
    ],
  );
});

test("pair order uses committed values refreshed by a prior in-flight flush", async () => {
  const { backend, store } = await loadedStore(baseSettings());
  const gate = backend.hold("send");
  await store.getState().persistDictationDelays(200, 500);
  const firstFlush = store.getState().flushPending();
  await gate.entered;

  await store.getState().persistDictationDelays(200, 1500);
  await store.getState().persistDictationDelays(1000, 1500);
  const secondFlush = store.getState().flushPending();
  gate.release();
  await firstFlush;
  await secondFlush;

  assert.equal(backend.settings.fragmentSilenceMs, 1000);
  assert.equal(backend.settings.sendSilenceMs, 1500);
  assert.equal(store.getState().writeFailed, false);
  assert.deepEqual(backend.calls, [
    ["fragment", 200],
    ["send", 500],
    ["send", 1500],
    ["fragment", 1000],
  ]);
});

test("failed dictation pair retries in order against committed values", async () => {
  const { backend, store } = await loadedStore(
    baseSettings({ fragmentSilenceMs: 200, sendSilenceMs: 500 }),
  );
  backend.failNext("send");
  await store.getState().persistDictationDelays(1000, 1500);
  await store.getState().flushPending();

  assert.equal(store.getState().writeFailed, true);
  assert.deepEqual(backend.calls, [["send", 1500]]);
  assert.equal(backend.settings.fragmentSilenceMs, 200);
  assert.equal(backend.settings.sendSilenceMs, 500);

  backend.calls.length = 0;
  store.getState().retrySave();
  await store.getState().flushPending();
  assert.equal(store.getState().writeFailed, false);
  assert.equal(backend.settings.fragmentSilenceMs, 1000);
  assert.equal(backend.settings.sendSilenceMs, 1500);
  assert.deepEqual(backend.calls, [
    ["send", 1500],
    ["fragment", 1000],
  ]);
});

test("invalid dictation pairs are never sent", async () => {
  const { backend, store } = await loadedStore(baseSettings());
  await store.getState().persistDictationDelays(3000, 2500);
  await store.getState().flushPending();
  assert.deepEqual(backend.calls, []);

  await store.getState().persistDictationDelays(200, 3100);
  await store.getState().persistDictationDelays(3200, 2500);
  await store.getState().flushPending();
  assert.equal(backend.settings.fragmentSilenceMs, 200);
  assert.equal(backend.settings.sendSilenceMs, 3100);
  assert.equal(
    backend.calls.some(([field, value]) => field === "fragment" && value === 3200),
    false,
  );
});
