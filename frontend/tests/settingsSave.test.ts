import { test } from "node:test";
import assert from "node:assert/strict";
import {
  applySuccessfulCapabilities,
  deriveSaveStatus,
  hasUpdates,
  isRetryAvailable,
  mergeUpdates,
  planAfterFlush,
  runSettingsOperations,
  saveFailureFallback,
  saveFailureOperation,
  SETTINGS_FIELDS,
  type PendingUpdates,
  type SettingsField,
  type SettingsOperations,
} from "../src/entities/settings/settingsSave.ts";
import {
  mergeDraftField,
  type DraftEdit,
} from "../src/pages/settings/settingsDraft.ts";

function makeOperations(
  calls: Array<[SettingsField, unknown]>,
  failing: Partial<Record<SettingsField, Error>> = {},
): SettingsOperations {
  return Object.fromEntries(
    SETTINGS_FIELDS.map((field) => [
      field,
      async (value: unknown) => {
        calls.push([field, value]);
        if (Object.prototype.hasOwnProperty.call(failing, field)) {
          throw failing[field];
        }
      },
    ]),
  ) as unknown as SettingsOperations;
}

test("hasUpdates treats explicit false, zero and empty strings as updates", () => {
  assert.equal(hasUpdates(null), false);
  assert.equal(hasUpdates({}), false);
  assert.equal(hasUpdates({ bargeIn: undefined }), false);
  assert.equal(hasUpdates({ bargeIn: false }), true);
  assert.equal(hasUpdates({ noiseSuppressionDb: 0 }), true);
  assert.equal(hasUpdates({ micSensitivityDb: 0 }), true);
  assert.equal(hasUpdates({ ttsVoice: "" }), true);
  assert.equal(hasUpdates({ microphoneEnabled: false }), true);
  assert.equal(hasUpdates({ lilyVoiceEnabled: false }), true);
});

test("mergeUpdates keeps the latest explicit false capability value", () => {
  const merged = mergeUpdates(
    { microphoneEnabled: true, lilyVoiceEnabled: true },
    { microphoneEnabled: false, lilyVoiceEnabled: false },
  );
  assert.deepEqual(merged, { microphoneEnabled: false, lilyVoiceEnabled: false });
});

test("mergeUpdates keeps latest value per field and ignores undefined fields", () => {
  const first: PendingUpdates = {
    defaultModel: {
      llmProfileId: "a",
      systemPrompt: null,
      params: { temperature: 0 },
    },
    bargeIn: true,
    ttsVoice: "alice",
  };
  const second: PendingUpdates = {
    bargeIn: false,
    ttsVoice: undefined,
    noiseSuppressionDb: 0,
  };
  const merged = mergeUpdates(first, null, second);

  assert.deepEqual(merged, {
    defaultModel: {
      llmProfileId: "a",
      systemPrompt: null,
      params: { temperature: 0 },
    },
    bargeIn: false,
    ttsVoice: "alice",
    noiseSuppressionDb: 0,
  });
});

test("mergeDraftField keeps an edit reverted while a save response is in flight", () => {
  // Server snapshot false; user sets true (save 1) then false (queued edit); save 1 returns true.
  const edit: DraftEdit<boolean> = { value: false };
  const stale = mergeDraftField({ hasPrevious: true, edit, next: true });
  assert.deepEqual(stale, { value: false, edit });

  // The later save response reports the latest value and releases the field.
  const confirmed = mergeDraftField({ hasPrevious: true, edit: stale.edit, next: false });
  assert.deepEqual(confirmed, { value: false });
});

test("mergeDraftField applies server values to untouched fields", () => {
  assert.deepEqual(mergeDraftField({ hasPrevious: true, next: true }), { value: true });
  assert.deepEqual(mergeDraftField({ hasPrevious: true, next: 0 }), { value: 0 });
  assert.deepEqual(mergeDraftField({ hasPrevious: true, next: "" }), { value: "" });
});

test("mergeDraftField accepts the first server snapshot", () => {
  assert.deepEqual(
    mergeDraftField({ hasPrevious: false, edit: { value: "draft" }, next: "saved" }),
    { value: "saved" },
  );
});

test("mergeDraftField protects falsy edits and releases them when confirmed", () => {
  const cases: Array<{ edited: unknown; next: unknown }> = [
    { edited: false, next: true },
    { edited: 0, next: 5 },
    { edited: "", next: "voice" },
    { edited: null, next: 0 },
  ];
  for (const { edited, next } of cases) {
    const edit = { value: edited };
    assert.deepEqual(mergeDraftField({ hasPrevious: true, edit, next }), {
      value: edited,
      edit,
    });
    assert.deepEqual(
      mergeDraftField({ hasPrevious: true, edit, next: edited }),
      { value: edited },
    );
  }
});

test("mergeDraftField protects composite params edits with custom equality", () => {
  interface ParamsLike {
    temperature: string;
    topP: string;
    stop: string;
  }
  const sameParams = (a: ParamsLike, b: ParamsLike): boolean =>
    a.temperature === b.temperature && a.topP === b.topP && a.stop === b.stop;

  const edit: DraftEdit<ParamsLike> = { value: { temperature: "0", topP: "", stop: "" } };
  const stale: ParamsLike = { temperature: "1", topP: "", stop: "" };
  const kept = mergeDraftField({
    hasPrevious: true,
    edit,
    next: stale,
    equal: sameParams,
  });
  assert.deepEqual(kept, { value: edit.value, edit });

  const confirmed: ParamsLike = { temperature: "0", topP: "", stop: "" };
  assert.deepEqual(
    mergeDraftField({ hasPrevious: true, edit: kept.edit, next: confirmed, equal: sameParams }),
    { value: confirmed },
  );
});

test("mergeDraftField protects nested defaultModel edits with custom equality", () => {
  interface DefaultModelLike {
    llmProfileId: string;
    systemPrompt: string;
    params: { temperature: string; topP: string; stop: string };
  }
  const sameModel = (a: DefaultModelLike, b: DefaultModelLike): boolean =>
    a.llmProfileId === b.llmProfileId &&
    a.systemPrompt === b.systemPrompt &&
    a.params.temperature === b.params.temperature &&
    a.params.topP === b.params.topP &&
    a.params.stop === b.params.stop;

  const edit: DraftEdit<DefaultModelLike> = {
    value: {
      llmProfileId: "p1",
      systemPrompt: "",
      params: { temperature: "0", topP: "", stop: "" },
    },
  };
  const stale: DefaultModelLike = {
    llmProfileId: "p2",
    systemPrompt: "",
    params: { temperature: "0", topP: "", stop: "" },
  };
  const kept = mergeDraftField({
    hasPrevious: true,
    edit,
    next: stale,
    equal: sameModel,
  });
  assert.deepEqual(kept, { value: edit.value, edit });
});

test("runSettingsOperations sends all fields and reports success", async () => {
  const calls: Array<[SettingsField, unknown]> = [];
  const batch: PendingUpdates = {
    defaultModel: {
      llmProfileId: "",
      systemPrompt: "",
      params: { temperature: 0, topP: null, stop: [] },
    },
    sttProfile: "",
    ttsProfile: "tts-1",
    arbiterProfileId: "",
    arbiterSystemPrompt: "",
    arbiterRetortPrompt: "retort prompt",
    ttsVoice: "",
    bargeIn: false,
    noiseSuppression: false,
    noiseSuppressionDb: 0,
    micSensitivityDb: 0,
    fragmentSilenceMs: 200,
    sendSilenceMs: 2500,
    ttsPhraseLimitRunes: 20,
    preserveThinking: false,
    microphoneEnabled: false,
    lilyVoiceEnabled: false,
    playbackVolume: 0,
    audioInputDevice: "",
    audioOutputDevice: "speaker-1",
  };
  const outcome = await runSettingsOperations(batch, makeOperations(calls));

  assert.equal(
    SETTINGS_FIELDS.length,
    new Set(SETTINGS_FIELDS).size,
    "SETTINGS_FIELDS must not contain duplicate fields",
  );
  assert.deepEqual(
    SETTINGS_FIELDS.filter((field) => batch[field] === undefined),
    [],
    "the full-field batch must cover every SETTINGS_FIELDS entry",
  );
  assert.equal(outcome.succeeded, true);
  assert.equal(outcome.firstError, undefined);
  assert.deepEqual(outcome.failed, {});
  assert.deepEqual(
    calls,
    SETTINGS_FIELDS.map((field) => [field, batch[field]]),
  );
});

test("runSettingsOperations tracks only failed fields on partial failure", async () => {
  const calls: Array<[SettingsField, unknown]> = [];
  const firstError = new Error("db out of range");
  const batch: PendingUpdates = {
    sttProfile: "stt-1",
    noiseSuppressionDb: 55,
    ttsVoice: "alice",
  };
  const outcome = await runSettingsOperations(
    batch,
    makeOperations(calls, { noiseSuppressionDb: firstError }),
  );

  assert.equal(outcome.succeeded, true);
  assert.equal(outcome.firstError, firstError);
  assert.deepEqual(outcome.failed, { noiseSuppressionDb: 55 });
  assert.deepEqual(calls, [
    ["sttProfile", "stt-1"],
    ["ttsVoice", "alice"],
    ["noiseSuppressionDb", 55],
  ]);
});

test("runSettingsOperations sends mic sensitivity including literal 0 and reports failure", async () => {
  const calls: Array<[SettingsField, unknown]> = [];
  const error = new Error("mic sensitivity rejected");
  const zero = await runSettingsOperations(
    { micSensitivityDb: 0 },
    makeOperations(calls),
  );
  assert.equal(zero.succeeded, true);
  assert.deepEqual(calls, [["micSensitivityDb", 0]]);

  const failedCalls: Array<[SettingsField, unknown]> = [];
  const failed = await runSettingsOperations(
    { micSensitivityDb: -50 },
    makeOperations(failedCalls, { micSensitivityDb: error }),
  );
  assert.equal(failed.succeeded, false);
  assert.equal(failed.firstError, error);
  assert.deepEqual(failed.failed, { micSensitivityDb: -50 });
});

test("runSettingsOperations orders the dictation pair against the committed pair", async () => {
  const raisingCalls: Array<[SettingsField, unknown]> = [];
  await runSettingsOperations(
    { fragmentSilenceMs: 1000, sendSilenceMs: 1500 },
    makeOperations(raisingCalls),
    { fragmentSilenceMs: 200, sendSilenceMs: 500 },
  );
  assert.deepEqual(raisingCalls, [
    ["sendSilenceMs", 1500],
    ["fragmentSilenceMs", 1000],
  ]);

  const loweringCalls: Array<[SettingsField, unknown]> = [];
  await runSettingsOperations(
    { fragmentSilenceMs: 500, sendSilenceMs: 1000 },
    makeOperations(loweringCalls),
    { fragmentSilenceMs: 3000, sendSilenceMs: 4000 },
  );
  assert.deepEqual(loweringCalls, [
    ["fragmentSilenceMs", 500],
    ["sendSilenceMs", 1000],
  ]);
});

test("runSettingsOperations skips the dependent dictation write after the first fails", async () => {
  const calls: Array<[SettingsField, unknown]> = [];
  const error = new Error("send rejected");
  const outcome = await runSettingsOperations(
    { fragmentSilenceMs: 1000, sendSilenceMs: 1500 },
    makeOperations(calls, { sendSilenceMs: error }),
    { fragmentSilenceMs: 200, sendSilenceMs: 500 },
  );
  assert.deepEqual(calls, [["sendSilenceMs", 1500]]);
  assert.equal(outcome.succeeded, false);
  assert.equal(outcome.firstError, error);
  assert.deepEqual(outcome.failed, {
    fragmentSilenceMs: 1000,
    sendSilenceMs: 1500,
  });
});

test("runSettingsOperations keeps capability failures independent on partial failure", async () => {
  const calls: Array<[SettingsField, unknown]> = [];
  const firstError = new Error("lily voice disabled rejected");
  const batch: PendingUpdates = {
    ttsVoice: "alice",
    microphoneEnabled: false,
    lilyVoiceEnabled: false,
  };
  const outcome = await runSettingsOperations(
    batch,
    makeOperations(calls, { lilyVoiceEnabled: firstError }),
  );

  assert.equal(outcome.succeeded, true);
  assert.equal(outcome.firstError, firstError);
  assert.deepEqual(outcome.failed, { lilyVoiceEnabled: false });
  assert.deepEqual(calls, [
    ["ttsVoice", "alice"],
    ["microphoneEnabled", false],
    ["lilyVoiceEnabled", false],
  ]);
});

test("applySuccessfulCapabilities patches only successful capability writes", () => {
  const settings = {
    microphoneEnabled: true,
    lilyVoiceEnabled: true,
    ttsVoice: "alice",
  };

  const both = applySuccessfulCapabilities(
    settings,
    { microphoneEnabled: false, lilyVoiceEnabled: false },
    {},
  );
  assert.deepEqual(both, {
    microphoneEnabled: false,
    lilyVoiceEnabled: false,
    ttsVoice: "alice",
  });

  const partial = applySuccessfulCapabilities(
    settings,
    { microphoneEnabled: false, lilyVoiceEnabled: false },
    { lilyVoiceEnabled: false },
  );
  assert.deepEqual(partial, {
    microphoneEnabled: false,
    lilyVoiceEnabled: true,
    ttsVoice: "alice",
  });

  const nonCapabilityFailure = applySuccessfulCapabilities(
    settings,
    { microphoneEnabled: false, ttsVoice: "bob" },
    { ttsVoice: "bob" },
  );
  assert.deepEqual(nonCapabilityFailure, {
    microphoneEnabled: false,
    lilyVoiceEnabled: true,
    ttsVoice: "alice",
  });
});

test("applySuccessfulCapabilities keeps committed values when capability writes fail", () => {
  const settings = {
    microphoneEnabled: true,
    lilyVoiceEnabled: true,
    ttsVoice: "alice",
  };

  const allFailed = applySuccessfulCapabilities(
    settings,
    { microphoneEnabled: false, lilyVoiceEnabled: false },
    { microphoneEnabled: false, lilyVoiceEnabled: false },
  );
  assert.equal(allFailed, settings);

  const unrelated = applySuccessfulCapabilities(settings, { ttsVoice: "bob" }, {});
  assert.equal(unrelated, settings);
});

test("runSettingsOperations reports every failed field when all fail", async () => {
  const calls: Array<[SettingsField, unknown]> = [];
  const first = new Error("first");
  const second = new Error("second");
  const batch: PendingUpdates = { sttProfile: "x", ttsVoice: "bob" };
  const outcome = await runSettingsOperations(
    batch,
    makeOperations(calls, { sttProfile: first, ttsVoice: second }),
  );

  assert.equal(outcome.succeeded, false);
  assert.equal(outcome.firstError, first);
  assert.deepEqual(outcome.failed, batch);
});

test("runSettingsOperations reports no success for an empty batch", async () => {
  const calls: Array<[SettingsField, unknown]> = [];
  const outcome = await runSettingsOperations({}, makeOperations(calls));

  assert.equal(outcome.succeeded, false);
  assert.equal(outcome.firstError, undefined);
  assert.deepEqual(outcome.failed, {});
  assert.deepEqual(calls, []);
});

test("planAfterFlush keeps only failed writes for retry", () => {
  const next = planAfterFlush({
    pending: {},
    failed: null,
    failedWrites: { ttsVoice: "alice" },
    refreshFailed: false,
  });

  assert.deepEqual(next, {
    pending: {},
    failed: { ttsVoice: "alice" },
    refreshFailed: false,
  });
});

test("planAfterFlush merges newer pending edits over failed writes", () => {
  const next = planAfterFlush({
    pending: { bargeIn: false, noiseSuppression: true },
    failed: null,
    failedWrites: { bargeIn: true, ttsVoice: "alice" },
    refreshFailed: false,
  });

  assert.deepEqual(next, {
    pending: { bargeIn: false, ttsVoice: "alice", noiseSuppression: true },
    failed: null,
    refreshFailed: false,
  });
});

test("planAfterFlush does not requeue writes when only refresh failed", () => {
  const next = planAfterFlush({
    pending: {},
    failed: null,
    failedWrites: {},
    refreshFailed: true,
  });

  assert.deepEqual(next, {
    pending: {},
    failed: null,
    refreshFailed: true,
  });
});

test("planAfterFlush keeps edits made while a failed refresh was running", () => {
  const next = planAfterFlush({
    pending: { ttsVoice: "bob" },
    failed: null,
    failedWrites: {},
    refreshFailed: true,
  });

  assert.deepEqual(next, {
    pending: { ttsVoice: "bob" },
    failed: null,
    refreshFailed: true,
  });
});

test("planAfterFlush clears refresh failure after a successful flush", () => {
  const next = planAfterFlush({
    pending: {},
    failed: null,
    failedWrites: {},
    refreshFailed: false,
  });

  assert.deepEqual(next, {
    pending: {},
    failed: null,
    refreshFailed: false,
  });
});

test("planAfterFlush keeps failed capability fields for retry with explicit false", () => {
  const next = planAfterFlush({
    pending: {},
    failed: null,
    failedWrites: { microphoneEnabled: false, lilyVoiceEnabled: false },
    refreshFailed: false,
  });

  assert.deepEqual(next, {
    pending: {},
    failed: { microphoneEnabled: false, lilyVoiceEnabled: false },
    refreshFailed: false,
  });
});

test("planAfterFlush merges newer capability edits over failed capability retries", () => {
  const next = planAfterFlush({
    pending: { microphoneEnabled: true },
    failed: null,
    failedWrites: { microphoneEnabled: false, lilyVoiceEnabled: false },
    refreshFailed: false,
  });

  assert.deepEqual(next, {
    pending: { microphoneEnabled: true, lilyVoiceEnabled: false },
    failed: null,
    refreshFailed: false,
  });
});

test("planAfterFlush keeps older failed fields ahead of a new failure retry", () => {
  const next = planAfterFlush({
    pending: {},
    failed: { bargeIn: true, ttsVoice: "old" },
    failedWrites: { ttsVoice: "new" },
    refreshFailed: false,
  });

  assert.deepEqual(next, {
    pending: {},
    failed: { bargeIn: true, ttsVoice: "new" },
    refreshFailed: false,
  });
});

test("deriveSaveStatus distinguishes each save state", () => {
  const base = {
    saving: false,
    pending: false,
    writeFailed: false,
    refreshFailed: false,
    lastSavedAt: null as number | null,
  };

  assert.equal(deriveSaveStatus(base), "idle");
  assert.equal(deriveSaveStatus({ ...base, pending: true }), "pending");
  assert.equal(deriveSaveStatus({ ...base, saving: true, pending: true }), "saving");
  assert.equal(
    deriveSaveStatus({ ...base, saving: true, writeFailed: true }),
    "saving",
  );
  assert.equal(
    deriveSaveStatus({ ...base, pending: true, writeFailed: true }),
    "pending",
  );
  assert.equal(
    deriveSaveStatus({ ...base, writeFailed: true, lastSavedAt: 1 }),
    "write-failed",
  );
  assert.equal(
    deriveSaveStatus({ ...base, refreshFailed: true, lastSavedAt: 1 }),
    "refresh-failed",
  );
  assert.equal(deriveSaveStatus({ ...base, lastSavedAt: 1 }), "saved");
  assert.equal(deriveSaveStatus({ ...base, lastSavedAt: 0 }), "saved");
});

test("dismissed error keeps a failed write unsaved and retryable", () => {
  // The error text is not a status input: hiding it cannot imply "Saved".
  const status = deriveSaveStatus({
    saving: false,
    pending: false,
    writeFailed: true,
    refreshFailed: false,
    lastSavedAt: 1,
  });

  assert.equal(status, "write-failed");
  assert.notEqual(status, "saved");
  assert.equal(isRetryAvailable(status), true);

  const refreshStatus = deriveSaveStatus({
    saving: false,
    pending: false,
    writeFailed: false,
    refreshFailed: true,
    lastSavedAt: 1,
  });
  assert.equal(refreshStatus, "refresh-failed");
  assert.equal(isRetryAvailable(refreshStatus), true);
});

test("isRetryAvailable is limited to failed writes and failed refreshes", () => {
  assert.equal(isRetryAvailable("write-failed"), true);
  assert.equal(isRetryAvailable("refresh-failed"), true);
  assert.equal(isRetryAvailable("idle"), false);
  assert.equal(isRetryAvailable("pending"), false);
  assert.equal(isRetryAvailable("saving"), false);
  assert.equal(isRetryAvailable("saved"), false);
});

test("save failure operation distinguishes failed writes from failed refreshes", () => {
  assert.equal(saveFailureOperation("write-failed"), "settings.save");
  assert.equal(saveFailureOperation("refresh-failed"), "settings.refresh");
  for (const status of ["idle", "pending", "saving", "saved"] as const) {
    assert.equal(saveFailureOperation(status), null, status);
  }
});

test("dismissed save failures keep a non-Saved fallback label", () => {
  assert.equal(saveFailureFallback("settings.save"), "Not saved");
  assert.equal(saveFailureFallback("settings.refresh"), "Could not reload settings");
  assert.notEqual(saveFailureFallback("settings.save"), "Saved");
  assert.notEqual(saveFailureFallback("settings.refresh"), "Saved");
});
