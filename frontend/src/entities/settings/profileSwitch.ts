import type { ModelProfile, UpdateDefaultModelArgs } from "../../shared/api/backend";

export interface ProfileSwitchState {
  pending: boolean;
  target: string | null;
  failedTarget: string | null;
  error: string | null;
}

export const IDLE_PROFILE_SWITCH: ProfileSwitchState = {
  pending: false,
  target: null,
  failedTarget: null,
  error: null,
};

export type ProfileSwitchOutcome = "saved" | "failed" | "superseded";

export interface ProfileSwitchResult {
  requestId: number;
  profileId: string;
  outcome: ProfileSwitchOutcome;
  diagnostic?: string;
}

export function startProfileSwitch(
  _previous: ProfileSwitchState,
  target: string,
): ProfileSwitchState {
  return {
    pending: true,
    target,
    failedTarget: null,
    error: null,
  };
}

export interface SettleProfileSwitchInput {
  requestId: number;
  latestRequestId: number;
  outcome: "saved" | "failed";
  target: string;
  diagnostic?: string | null;
  previousState: ProfileSwitchState;
}

export function settleProfileSwitch(
  input: SettleProfileSwitchInput,
): ProfileSwitchState {
  if (input.requestId !== input.latestRequestId) {
    return input.previousState;
  }
  if (input.outcome === "saved") {
    return IDLE_PROFILE_SWITCH;
  }
  return {
    pending: false,
    target: null,
    failedTarget: input.target,
    error: input.diagnostic ?? null,
  };
}

export function cancelProfileSwitch(
  previousState: ProfileSwitchState,
  requestId: number,
  latestRequestId: number,
): ProfileSwitchState {
  if (requestId !== latestRequestId) {
    return previousState;
  }
  return IDLE_PROFILE_SWITCH;
}

export function clearProfileSwitchFailure(
  previousState: ProfileSwitchState,
): ProfileSwitchState {
  if (previousState.pending) {
    return previousState;
  }
  if (previousState.failedTarget === null && previousState.error === null) {
    return previousState;
  }
  return IDLE_PROFILE_SWITCH;
}

export function defaultModelArgsFromProfile(
  model: ModelProfile,
): UpdateDefaultModelArgs {
  const params = model.params;
  return {
    llmProfileId: model.llmProfileId,
    systemPrompt: model.systemPrompt,
    params: {
      temperature: params.temperature,
      topP: params.topP,
      topK: params.topK,
      maxTokens: params.maxTokens,
      presencePenalty: params.presencePenalty,
      frequencyPenalty: params.frequencyPenalty,
      stop: [...params.stop],
      seed: params.seed,
    },
  };
}

export function withProfileId(
  args: UpdateDefaultModelArgs,
  profileId: string,
): UpdateDefaultModelArgs {
  const stop = args.params.stop;
  return {
    ...args,
    llmProfileId: profileId,
    params: {
      ...args.params,
      ...(Array.isArray(stop) ? { stop: [...stop] } : {}),
    },
  };
}

export function cloneDefaultModelArgs(
  args: UpdateDefaultModelArgs,
): UpdateDefaultModelArgs {
  return withProfileId(args, args.llmProfileId);
}

export interface EffectiveDefaultModelSources {
  pending?: UpdateDefaultModelArgs;
  inFlight?: UpdateDefaultModelArgs;
  failed?: UpdateDefaultModelArgs;
  unrefreshed?: UpdateDefaultModelArgs | null;
  committed?: ModelProfile | null;
}

export function resolveEffectiveDefaultModelArgs(
  sources: EffectiveDefaultModelSources,
): UpdateDefaultModelArgs | null {
  if (sources.pending !== undefined) {
    return sources.pending;
  }
  if (sources.inFlight !== undefined) {
    return sources.inFlight;
  }
  if (sources.failed !== undefined) {
    return sources.failed;
  }
  if (sources.unrefreshed !== undefined && sources.unrefreshed !== null) {
    return sources.unrefreshed;
  }
  if (sources.committed) {
    return defaultModelArgsFromProfile(sources.committed);
  }
  return null;
}

function updateArgsMatchCommitted(
  args: UpdateDefaultModelArgs,
  committed: ModelProfile,
): boolean {
  if (
    args.llmProfileId !== committed.llmProfileId ||
    args.systemPrompt !== committed.systemPrompt
  ) {
    return false;
  }
  const params = args.params;
  const materialized = committed.params;
  if (
    params.temperature !== materialized.temperature ||
    params.topP !== materialized.topP ||
    params.topK !== materialized.topK ||
    params.maxTokens !== materialized.maxTokens ||
    params.presencePenalty !== materialized.presencePenalty ||
    params.frequencyPenalty !== materialized.frequencyPenalty ||
    (params.seed ?? null) !== materialized.seed
  ) {
    return false;
  }
  const stop = params.stop;
  if (!Array.isArray(stop) || stop.length !== materialized.stop.length) {
    return false;
  }
  return stop.every((item, index) => item === materialized.stop[index]);
}

export interface FailedProfileCleanupInput {
  failedModel: UpdateDefaultModelArgs;
  committed: ModelProfile | null;
  selectorTarget: string | null;
}

export interface FailedProfileCleanupResult {
  failedModel: UpdateDefaultModelArgs | null;
  selectorFailed: boolean;
}

export function cleanupFailedProfileSwitch(
  input: FailedProfileCleanupInput,
): FailedProfileCleanupResult {
  if (
    input.selectorTarget === null ||
    input.failedModel.llmProfileId !== input.selectorTarget
  ) {
    return { failedModel: input.failedModel, selectorFailed: false };
  }
  if (!input.committed) {
    return { failedModel: input.failedModel, selectorFailed: true };
  }
  const restored = withProfileId(input.failedModel, input.committed.llmProfileId);
  return {
    failedModel: updateArgsMatchCommitted(restored, input.committed)
      ? null
      : restored,
    selectorFailed: true,
  };
}

export interface PendingProfileCleanupInput {
  pendingModel: UpdateDefaultModelArgs;
  committed: ModelProfile | null;
  failedTarget: string | null;
}

export function cleanupPendingProfileSwitch(
  input: PendingProfileCleanupInput,
): UpdateDefaultModelArgs | null {
  if (
    input.failedTarget === null ||
    input.pendingModel.llmProfileId !== input.failedTarget ||
    !input.committed
  ) {
    return input.pendingModel;
  }
  const restored = withProfileId(input.pendingModel, input.committed.llmProfileId);
  return updateArgsMatchCommitted(restored, input.committed) ? null : restored;
}

export function applySuccessfulDefaultModel<
  T extends { defaultModel: ModelProfile },
>(
  settings: T,
  batchModel: UpdateDefaultModelArgs | undefined,
  failedModel: UpdateDefaultModelArgs | undefined,
): T {
  if (!batchModel || failedModel) {
    return settings;
  }
  if (
    settings.defaultModel.llmProfileId === batchModel.llmProfileId &&
    settings.defaultModel.systemPrompt === batchModel.systemPrompt
  ) {
    return settings;
  }
  return {
    ...settings,
    defaultModel: {
      ...settings.defaultModel,
      llmProfileId: batchModel.llmProfileId,
      systemPrompt: batchModel.systemPrompt,
    },
  };
}
