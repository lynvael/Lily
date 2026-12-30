import type { UpdateDefaultModelArgs } from "../../shared/api/backend";

export interface PendingUpdates {
  defaultModel?: UpdateDefaultModelArgs;
  sttProfile?: string;
  ttsProfile?: string;
  arbiterProfileId?: string;
  arbiterSystemPrompt?: string;
  arbiterRetortPrompt?: string;
  ttsVoice?: string;
  bargeIn?: boolean;
  noiseSuppression?: boolean;
  noiseSuppressionDb?: number;
  micSensitivityDb?: number;
  fragmentSilenceMs?: number;
  sendSilenceMs?: number;
  ttsPhraseLimitRunes?: number;
  preserveThinking?: boolean;
  microphoneEnabled?: boolean;
  lilyVoiceEnabled?: boolean;
  playbackVolume?: number;
  audioInputDevice?: string;
  audioOutputDevice?: string;
}

// One typed map is the single contract: a PendingUpdates field missing here
// (or listed here without existing in PendingUpdates) fails typechecking.
const SETTINGS_FIELD_MAP = {
  defaultModel: true,
  sttProfile: true,
  ttsProfile: true,
  arbiterProfileId: true,
  arbiterSystemPrompt: true,
  arbiterRetortPrompt: true,
  ttsVoice: true,
  bargeIn: true,
  noiseSuppression: true,
  noiseSuppressionDb: true,
  micSensitivityDb: true,
  fragmentSilenceMs: true,
  sendSilenceMs: true,
  ttsPhraseLimitRunes: true,
  preserveThinking: true,
  microphoneEnabled: true,
  lilyVoiceEnabled: true,
  playbackVolume: true,
  audioInputDevice: true,
  audioOutputDevice: true,
} as const satisfies Record<keyof PendingUpdates, true>;

export type SettingsField = keyof typeof SETTINGS_FIELD_MAP;

export const SETTINGS_FIELDS: readonly SettingsField[] = Object.keys(
  SETTINGS_FIELD_MAP,
) as SettingsField[];

export type SettingsOperations = {
  [K in SettingsField]: (value: NonNullable<PendingUpdates[K]>) => Promise<void>;
};

function copyField<K extends SettingsField>(
  target: PendingUpdates,
  source: PendingUpdates,
  field: K,
): void {
  const value = source[field];
  if (value !== undefined) {
    target[field] = value;
  }
}

export function hasUpdates(
  updates: PendingUpdates | null,
): updates is PendingUpdates {
  return (
    updates !== null &&
    SETTINGS_FIELDS.some((field) => updates[field] !== undefined)
  );
}

export function mergeUpdates(
  ...sources: Array<PendingUpdates | null | undefined>
): PendingUpdates {
  const merged: PendingUpdates = {};
  for (const source of sources) {
    if (!source) {
      continue;
    }
    for (const field of SETTINGS_FIELDS) {
      copyField(merged, source, field);
    }
  }
  return merged;
}

export interface CapabilitySettings {
  microphoneEnabled: boolean;
  lilyVoiceEnabled: boolean;
}

export function applySuccessfulCapabilities<T extends CapabilitySettings>(
  settings: T,
  batch: PendingUpdates,
  failedWrites: PendingUpdates,
): T {
  const patch: Partial<CapabilitySettings> = {};
  if (
    batch.microphoneEnabled !== undefined &&
    failedWrites.microphoneEnabled === undefined
  ) {
    patch.microphoneEnabled = batch.microphoneEnabled;
  }
  if (
    batch.lilyVoiceEnabled !== undefined &&
    failedWrites.lilyVoiceEnabled === undefined
  ) {
    patch.lilyVoiceEnabled = batch.lilyVoiceEnabled;
  }
  if (patch.microphoneEnabled === undefined && patch.lilyVoiceEnabled === undefined) {
    return settings;
  }
  return { ...settings, ...patch };
}

export interface OperationOutcome {
  failed: PendingUpdates;
  firstError: unknown;
  succeeded: boolean;
}

export async function runSettingsOperations(
  batch: PendingUpdates,
  operations: SettingsOperations,
  committed?: SettingsPairCommit,
): Promise<OperationOutcome> {
  const failed: PendingUpdates = {};
  let firstError: unknown;
  let hasError = false;
  let succeeded = false;
  let dictationFailed = false;
  let dictationError: unknown;

  for (const field of orderSettingsFields(batch, committed)) {
    if (batch[field] === undefined) {
      continue;
    }
    if (
      dictationFailed &&
      (field === "fragmentSilenceMs" || field === "sendSilenceMs")
    ) {
      // The pair is one intent: the second write would violate the unchanged
      // committed value, so keep it failed for an ordered retry.
      copyField(failed, batch, field);
      if (!hasError) {
        firstError = dictationError;
        hasError = true;
      }
      continue;
    }
    try {
      const run = operations[field] as (value: unknown) => Promise<void>;
      await run(batch[field]);
      succeeded = true;
    } catch (error) {
      copyField(failed, batch, field);
      if (field === "fragmentSilenceMs" || field === "sendSilenceMs") {
        dictationFailed = true;
        dictationError = error;
      }
      if (!hasError) {
        firstError = error;
        hasError = true;
      }
    }
  }

  return { failed, firstError, succeeded };
}

export interface SettingsPairCommit {
  fragmentSilenceMs: number;
  sendSilenceMs: number;
}

/**
 * Orders one batch's writes. The dictation pair is ordered against the pair
 * committed at execution time: raising the fragment above the committed send
 * pause writes send first; otherwise fragment first is valid.
 */
export function orderSettingsFields(
  batch: PendingUpdates,
  committed?: SettingsPairCommit,
): SettingsField[] {
  const fields = [...SETTINGS_FIELDS];
  if (
    !committed ||
    batch.fragmentSilenceMs === undefined ||
    batch.sendSilenceMs === undefined
  ) {
    return fields;
  }
  if (batch.fragmentSilenceMs > committed.sendSilenceMs) {
    const fragmentIndex = fields.indexOf("fragmentSilenceMs");
    const sendIndex = fields.indexOf("sendSilenceMs");
    if (fragmentIndex >= 0 && sendIndex > fragmentIndex) {
      const [send] = fields.splice(sendIndex, 1);
      fields.splice(fragmentIndex, 0, send);
    }
  }
  return fields;
}

export interface SaveQueueState {
  pending: PendingUpdates;
  failed: PendingUpdates | null;
  refreshFailed: boolean;
}

export interface FlushPlanInput {
  pending: PendingUpdates;
  failed: PendingUpdates | null;
  failedWrites: PendingUpdates;
  refreshFailed: boolean;
}

export function planAfterFlush(input: FlushPlanInput): SaveQueueState {
  const { pending, failed, failedWrites, refreshFailed } = input;

  if (hasUpdates(failedWrites)) {
    const unsaved = mergeUpdates(failed, failedWrites);
    // Edits arrived while saving: retry failed fields together with them.
    if (hasUpdates(pending)) {
      return {
        pending: mergeUpdates(unsaved, pending),
        failed: null,
        refreshFailed: false,
      };
    }
    return { pending: {}, failed: unsaved, refreshFailed: false };
  }

  return {
    pending,
    failed: hasUpdates(failed) ? failed : null,
    refreshFailed,
  };
}

export type SaveStatus =
  | "idle"
  | "pending"
  | "saving"
  | "write-failed"
  | "refresh-failed"
  | "saved";

export interface SaveStatusInput {
  saving: boolean;
  pending: boolean;
  writeFailed: boolean;
  refreshFailed: boolean;
  lastSavedAt: number | null;
}

export function deriveSaveStatus(input: SaveStatusInput): SaveStatus {
  if (input.saving) {
    return "saving";
  }
  if (input.pending) {
    return "pending";
  }
  if (input.writeFailed) {
    return "write-failed";
  }
  if (input.refreshFailed) {
    return "refresh-failed";
  }
  return input.lastSavedAt !== null ? "saved" : "idle";
}

export function isRetryAvailable(status: SaveStatus): boolean {
  return status === "write-failed" || status === "refresh-failed";
}

export type SaveFailureOperation = "settings.save" | "settings.refresh";

export function saveFailureOperation(status: SaveStatus): SaveFailureOperation | null {
  if (status === "write-failed") {
    return "settings.save";
  }
  if (status === "refresh-failed") {
    return "settings.refresh";
  }
  return null;
}

export function saveFailureFallback(operation: SaveFailureOperation): string {
  return operation === "settings.save" ? "Not saved" : "Could not reload settings";
}
