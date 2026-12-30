import { test } from "node:test";
import assert from "node:assert/strict";
import type { ModelProfile, UpdateDefaultModelArgs } from "../src/shared/api/backend.ts";
import {
  applySuccessfulDefaultModel,
  cancelProfileSwitch,
  cleanupFailedProfileSwitch,
  cleanupPendingProfileSwitch,
  clearProfileSwitchFailure,
  defaultModelArgsFromProfile,
  IDLE_PROFILE_SWITCH,
  resolveEffectiveDefaultModelArgs,
  settleProfileSwitch,
  startProfileSwitch,
  withProfileId,
} from "../src/entities/settings/profileSwitch.ts";
import { mergeUpdates } from "../src/entities/settings/settingsSave.ts";

const committed: ModelProfile = {
  llmProfileId: "openai-main",
  systemPrompt: "Be brief.",
  params: {
    temperature: 0.7,
    topP: 1,
    topK: 0,
    maxTokens: 2048,
    presencePenalty: 0,
    frequencyPenalty: 0,
    stop: ["STOP"],
    seed: null,
  },
};

function args(overrides: Partial<UpdateDefaultModelArgs> = {}): UpdateDefaultModelArgs {
  return {
    llmProfileId: "openai-main",
    systemPrompt: "Be brief.",
    params: {
      temperature: 0,
      topP: null,
      topK: null,
      maxTokens: 2048,
      presencePenalty: null,
      frequencyPenalty: null,
      stop: null,
      seed: null,
    },
    ...overrides,
  };
}

test("withProfileId changes only the profile id and keeps prompt, nullable params and stop copy", () => {
  const base = args({ systemPrompt: "Keep this prompt." });
  const switched = withProfileId(base, "openai-fast");

  assert.equal(switched.llmProfileId, "openai-fast");
  assert.equal(switched.systemPrompt, "Keep this prompt.");
  assert.deepEqual(switched.params, base.params);
  assert.equal(base.llmProfileId, "openai-main");
  assert.notEqual(switched.params, base.params);

  const stops = args({ params: { ...base.params, stop: ["A", "B"] } });
  const switchedStops = withProfileId(stops, "openai-fast");
  assert.deepEqual(switchedStops.params.stop, ["A", "B"]);
  assert.notEqual(switchedStops.params.stop, stops.params.stop);
});

test("defaultModelArgsFromProfile preserves materialized params and copies stop", () => {
  const modelArgs = defaultModelArgsFromProfile(committed);
  assert.deepEqual(modelArgs, {
    llmProfileId: "openai-main",
    systemPrompt: "Be brief.",
    params: {
      temperature: 0.7,
      topP: 1,
      topK: 0,
      maxTokens: 2048,
      presencePenalty: 0,
      frequencyPenalty: 0,
      stop: ["STOP"],
      seed: null,
    },
  });
  modelArgs.params.stop?.push("MUTATED");
  assert.deepEqual(committed.params.stop, ["STOP"]);
});

test("effective default-model args follow pending -> in-flight -> failed -> committed order", () => {
  const committedModel = committed;
  const failed = args({ llmProfileId: "failed", systemPrompt: "failed prompt" });
  const inFlight = args({ llmProfileId: "inflight", systemPrompt: "inflight prompt" });
  const pending = args({ llmProfileId: "pending", systemPrompt: "pending prompt" });

  assert.equal(
    resolveEffectiveDefaultModelArgs({ pending, inFlight, failed, committed: committedModel }),
    pending,
  );
  assert.equal(
    resolveEffectiveDefaultModelArgs({ inFlight, failed, committed: committedModel }),
    inFlight,
  );
  assert.equal(
    resolveEffectiveDefaultModelArgs({ failed, committed: committedModel }),
    failed,
  );
  assert.deepEqual(
    resolveEffectiveDefaultModelArgs({ committed: committedModel }),
    defaultModelArgsFromProfile(committedModel),
  );
  assert.equal(resolveEffectiveDefaultModelArgs({}), null);
});

test("a pending prompt edit is preserved when switching profile", () => {
  const pendingEdit = args({ systemPrompt: "Pending prompt edit." });
  const effective = resolveEffectiveDefaultModelArgs({
    pending: pendingEdit,
    committed,
  });
  assert.notEqual(effective, null);
  const switched = withProfileId(effective, "openai-fast");
  assert.equal(switched.llmProfileId, "openai-fast");
  assert.equal(switched.systemPrompt, "Pending prompt edit.");
  assert.deepEqual(switched.params, pendingEdit.params);
});

test("rapid A/B/C switches keep the latest target and ignore older completions", () => {
  let state = startProfileSwitch(IDLE_PROFILE_SWITCH, "a");
  assert.deepEqual(state, {
    pending: true,
    target: "a",
    failedTarget: null,
    error: null,
  });
  state = startProfileSwitch(state, "b");
  state = startProfileSwitch(state, "c");
  assert.equal(state.pending, true);
  assert.equal(state.target, "c");

  const afterOlderFailure = settleProfileSwitch({
    requestId: 1,
    latestRequestId: 3,
    outcome: "failed",
    target: "a",
    diagnostic: "old failure",
    previousState: state,
  });
  assert.equal(afterOlderFailure, state);

  const afterOlderSuccess = settleProfileSwitch({
    requestId: 2,
    latestRequestId: 3,
    outcome: "saved",
    target: "b",
    previousState: state,
  });
  assert.equal(afterOlderSuccess, state);

  const afterLatestSuccess = settleProfileSwitch({
    requestId: 3,
    latestRequestId: 3,
    outcome: "saved",
    target: "c",
    previousState: state,
  });
  assert.deepEqual(afterLatestSuccess, IDLE_PROFILE_SWITCH);
});

test("an older failure cannot roll back a newer choice, while the latest failure reverts with retry intent", () => {
  const newerPending = startProfileSwitch(IDLE_PROFILE_SWITCH, "newer");
  const olderFailure = settleProfileSwitch({
    requestId: 1,
    latestRequestId: 2,
    outcome: "failed",
    target: "older",
    diagnostic: "older failed",
    previousState: newerPending,
  });
  assert.deepEqual(olderFailure, newerPending);

  const latestFailure = settleProfileSwitch({
    requestId: 2,
    latestRequestId: 2,
    outcome: "failed",
    target: "newer",
    diagnostic: "newer failed",
    previousState: newerPending,
  });
  assert.deepEqual(latestFailure, {
    pending: false,
    target: null,
    failedTarget: "newer",
    error: "newer failed",
  });
});

test("a failed selector write is rolled back and cannot be activated by a later unrelated edit", () => {
  const failedModel = withProfileId(defaultModelArgsFromProfile(committed), "openai-fast");
  const cleaned = cleanupFailedProfileSwitch({
    failedModel,
    committed,
    selectorTarget: "openai-fast",
  });
  assert.equal(cleaned.selectorFailed, true);
  assert.equal(cleaned.failedModel, null);

  const failedAfterCleanup = cleaned.failedModel
    ? { defaultModel: cleaned.failedModel }
    : null;
  const merged = mergeUpdates(failedAfterCleanup, {}, { bargeIn: true });
  assert.deepEqual(merged, { bargeIn: true });

  const bundledPrompt = { ...failedModel, systemPrompt: "Pending settings prompt" };
  const bundled = cleanupFailedProfileSwitch({
    failedModel: bundledPrompt,
    committed,
    selectorTarget: "openai-fast",
  });
  assert.equal(bundled.selectorFailed, true);
  assert.equal(bundled.failedModel?.llmProfileId, "openai-main");
  assert.equal(bundled.failedModel?.systemPrompt, "Pending settings prompt");

  const unrelated = cleanupFailedProfileSwitch({
    failedModel,
    committed,
    selectorTarget: null,
  });
  assert.equal(unrelated.selectorFailed, false);
  assert.equal(unrelated.failedModel, failedModel);
});

test("successful profile write retains committed selection even without a refresh response", () => {
  const settings = { defaultModel: committed };
  const batch = withProfileId(defaultModelArgsFromProfile(committed), "openai-fast");
  const patched = applySuccessfulDefaultModel(settings, batch, undefined);
  assert.equal(patched.defaultModel.llmProfileId, "openai-fast");
  assert.equal(patched.defaultModel.systemPrompt, committed.systemPrompt);
  assert.equal(applySuccessfulDefaultModel(settings, batch, batch), settings);
  assert.equal(applySuccessfulDefaultModel(settings, undefined, undefined), settings);
});

test("cancelling a dropped pending switch clears only the latest request", () => {
  const pending = startProfileSwitch(IDLE_PROFILE_SWITCH, "b");
  assert.deepEqual(cancelProfileSwitch(pending, 1, 2), pending);
  assert.deepEqual(cancelProfileSwitch(pending, 2, 2), IDLE_PROFILE_SWITCH);
});

test("unrefreshed successful default-model args sit between failed and stale committed", () => {
  const failed = args({ llmProfileId: "failed", systemPrompt: "failed prompt" });
  const pending = args({ llmProfileId: "pending", systemPrompt: "pending prompt" });
  const inFlight = args({ llmProfileId: "inflight", systemPrompt: "inflight prompt" });
  const written = withProfileId(
    args({
      systemPrompt: "Saved prompt.",
      params: { temperature: 0.2, topP: null, stop: ["END"], seed: 7 },
    }),
    "openai-fast",
  );

  assert.equal(
    resolveEffectiveDefaultModelArgs({
      unrefreshed: written,
      committed,
    }),
    written,
  );
  assert.equal(
    resolveEffectiveDefaultModelArgs({
      failed,
      unrefreshed: written,
      committed,
    }),
    failed,
  );
  assert.equal(
    resolveEffectiveDefaultModelArgs({
      pending,
      inFlight,
      failed,
      unrefreshed: written,
      committed,
    }),
    pending,
  );

  const effective = resolveEffectiveDefaultModelArgs({
    unrefreshed: written,
    committed,
  });
  assert.notEqual(effective, null);
  const next = withProfileId(effective, "third-profile");
  assert.equal(next.llmProfileId, "third-profile");
  assert.equal(next.systemPrompt, "Saved prompt.");
  assert.deepEqual(next.params, {
    temperature: 0.2,
    topP: null,
    stop: ["END"],
    seed: 7,
  });
});

test("failed switch cleanup neutralizes a matching queued default-model edit", () => {
  const pendingWithoutChanges = withProfileId(
    defaultModelArgsFromProfile(committed),
    "openai-fast",
  );
  assert.equal(
    cleanupPendingProfileSwitch({
      pendingModel: pendingWithoutChanges,
      committed,
      failedTarget: "openai-fast",
    }),
    null,
  );

  const stop = ["PENDING"];
  const pendingPrompt = withProfileId(
    args({
      systemPrompt: "Queued prompt edit.",
      params: { temperature: 0.1, stop },
    }),
    "openai-fast",
  );
  const cleanedPrompt = cleanupPendingProfileSwitch({
    pendingModel: pendingPrompt,
    committed,
    failedTarget: "openai-fast",
  });
  assert.notEqual(cleanedPrompt, null);
  assert.equal(cleanedPrompt?.llmProfileId, "openai-main");
  assert.equal(cleanedPrompt?.systemPrompt, "Queued prompt edit.");
  assert.equal(cleanedPrompt?.params.temperature, 0.1);
  assert.deepEqual(cleanedPrompt?.params.stop, ["PENDING"]);
  assert.notEqual(cleanedPrompt?.params.stop, stop);

  const pendingDifferent = withProfileId(pendingPrompt, "explicit-third-profile");
  const keptDifferent = cleanupPendingProfileSwitch({
    pendingModel: pendingDifferent,
    committed,
    failedTarget: "openai-fast",
  });
  assert.equal(keptDifferent, pendingDifferent);
  assert.equal(keptDifferent?.llmProfileId, "explicit-third-profile");

  assert.equal(
    cleanupPendingProfileSwitch({
      pendingModel: pendingPrompt,
      committed,
      failedTarget: null,
    }),
    pendingPrompt,
  );
});

test("clearProfileSwitchFailure clears settled failures but never an active switch", () => {
  const pending = startProfileSwitch(IDLE_PROFILE_SWITCH, "next");
  assert.equal(clearProfileSwitchFailure(pending), pending);

  const failed = {
    pending: false,
    target: null,
    failedTarget: "openai-fast",
    error: "failed",
  };
  assert.deepEqual(clearProfileSwitchFailure(failed), IDLE_PROFILE_SWITCH);
  assert.equal(clearProfileSwitchFailure(IDLE_PROFILE_SWITCH), IDLE_PROFILE_SWITCH);
});
