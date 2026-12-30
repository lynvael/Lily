import type { Settings } from "../../shared/api/backend";
// Explicit .ts extensions keep this pure module importable by node:test.
import {
  DEFAULT_BARGE_IN,
  DEFAULT_FRAGMENT_SILENCE_MS,
  DEFAULT_LILY_VOICE_ENABLED,
  DEFAULT_MIC_SENSITIVITY_DB,
  DEFAULT_MICROPHONE_ENABLED,
  DEFAULT_NOISE_SUPPRESSION,
  DEFAULT_NOISE_SUPPRESSION_DB,
  DEFAULT_PRESERVE_THINKING,
  DEFAULT_SEND_SILENCE_MS,
  DEFAULT_TTS_PHRASE_LIMIT_RUNES,
  MAX_ARBITER_PROMPT_LENGTH,
  MAX_FRAGMENT_SILENCE_MS,
  MAX_SEND_SILENCE_MS,
  MAX_TTS_VOICE_LENGTH,
  MIN_FRAGMENT_SILENCE_MS,
  MIN_SEND_SILENCE_MS,
} from "../../shared/api/defaults.ts";
import {
  draftFromParams,
  draftsEqual,
  emptyParamsDraft,
  type ParamsDraft,
} from "./sampling.ts";

export interface DraftEdit<T> {
  value: T;
}

export interface DraftFieldMergeInput<T> {
  hasPrevious: boolean;
  edit?: DraftEdit<T>;
  next: T;
  equal?: (a: T, b: T) => boolean;
}

export interface DraftFieldMergeResult<T> {
  value: T;
  edit?: DraftEdit<T>;
}

// An in-flight save response can predate an edit made while it was running;
// an edited field stays protected until the server reports the same value.
export function mergeDraftField<T>(
  input: DraftFieldMergeInput<T>,
): DraftFieldMergeResult<T> {
  const equal = input.equal ?? ((a: T, b: T) => a === b);
  if (!input.hasPrevious || input.edit === undefined) {
    return { value: input.next };
  }
  if (equal(input.edit.value, input.next)) {
    return { value: input.next };
  }
  return { value: input.edit.value, edit: input.edit };
}

export interface DraftValues {
  llmProfileId: string;
  systemPrompt: string;
  params: ParamsDraft;
  sttProfile: string;
  ttsProfile: string;
  arbiterProfileId: string;
  arbiterSystemPrompt: string;
  arbiterRetortPrompt: string;
  ttsVoice: string;
  bargeIn: boolean;
  noiseSuppression: boolean;
  noiseSuppressionDb: number;
  micSensitivityDb: number;
  fragmentSilenceMs: number;
  sendSilenceMs: number;
  ttsPhraseLimitRunes: number;
  preserveThinking: boolean;
  microphoneEnabled: boolean;
  lilyVoiceEnabled: boolean;
  playbackVolume: number;
  audioInputDevice: string;
  audioOutputDevice: string;
}

export type DraftField = keyof DraftValues;

export type EditedDraftValues = Partial<Record<DraftField, DraftEdit<unknown>>>;

export type UpdateDraftField = <K extends DraftField>(
  field: K,
  value: DraftValues[K],
) => void;

export function emptySettingsDraft(): DraftValues {
  return {
    llmProfileId: "",
    systemPrompt: "",
    params: emptyParamsDraft(),
    sttProfile: "",
    ttsProfile: "",
    arbiterProfileId: "",
    arbiterSystemPrompt: "",
    arbiterRetortPrompt: "",
    ttsVoice: "",
    bargeIn: DEFAULT_BARGE_IN,
    noiseSuppression: DEFAULT_NOISE_SUPPRESSION,
    noiseSuppressionDb: DEFAULT_NOISE_SUPPRESSION_DB,
    micSensitivityDb: DEFAULT_MIC_SENSITIVITY_DB,
    fragmentSilenceMs: DEFAULT_FRAGMENT_SILENCE_MS,
    sendSilenceMs: DEFAULT_SEND_SILENCE_MS,
    ttsPhraseLimitRunes: DEFAULT_TTS_PHRASE_LIMIT_RUNES,
    preserveThinking: DEFAULT_PRESERVE_THINKING,
    microphoneEnabled: DEFAULT_MICROPHONE_ENABLED,
    lilyVoiceEnabled: DEFAULT_LILY_VOICE_ENABLED,
    playbackVolume: 1,
    audioInputDevice: "",
    audioOutputDevice: "",
  };
}

export function draftValuesFromSettings(settings: Settings): DraftValues {
  const saved = settings.defaultModel;
  return {
    llmProfileId: saved.llmProfileId,
    systemPrompt: saved.systemPrompt,
    params: draftFromParams(saved.params),
    sttProfile: settings.sttProfile,
    ttsProfile: settings.ttsProfile,
    arbiterProfileId: settings.arbiterProfileId,
    arbiterSystemPrompt: settings.arbiterSystemPrompt,
    arbiterRetortPrompt: settings.arbiterRetortPrompt,
    ttsVoice: settings.ttsVoice,
    bargeIn: settings.bargeIn,
    noiseSuppression: settings.noiseSuppression,
    noiseSuppressionDb: settings.noiseSuppressionDb,
    micSensitivityDb: settings.micSensitivityDb,
    fragmentSilenceMs: settings.fragmentSilenceMs,
    sendSilenceMs: settings.sendSilenceMs,
    ttsPhraseLimitRunes: settings.ttsPhraseLimitRunes,
    preserveThinking: settings.preserveThinking,
    microphoneEnabled: settings.microphoneEnabled,
    lilyVoiceEnabled: settings.lilyVoiceEnabled,
    playbackVolume: settings.playbackVolume,
    audioInputDevice: settings.audioInputDevice,
    audioOutputDevice: settings.audioOutputDevice,
  };
}

export interface SyncedDraft {
  draft: DraftValues;
  edited: EditedDraftValues;
}

export function syncSettingsDraft(
  hasPrevious: boolean,
  edited: EditedDraftValues,
  next: DraftValues,
): SyncedDraft {
  const nextEdited: EditedDraftValues = {};
  const syncField = <K extends DraftField>(
    field: K,
    value: DraftValues[K],
    equal?: (a: DraftValues[K], b: DraftValues[K]) => boolean,
  ): DraftValues[K] => {
    const merged = mergeDraftField<DraftValues[K]>({
      hasPrevious,
      next: value,
      edit: edited[field] as DraftEdit<DraftValues[K]> | undefined,
      equal,
    });
    if (merged.edit) {
      nextEdited[field] = merged.edit as DraftEdit<unknown>;
    }
    return merged.value;
  };

  return {
    draft: {
      llmProfileId: syncField("llmProfileId", next.llmProfileId),
      systemPrompt: syncField("systemPrompt", next.systemPrompt),
      params: syncField("params", next.params, draftsEqual),
      sttProfile: syncField("sttProfile", next.sttProfile),
      ttsProfile: syncField("ttsProfile", next.ttsProfile),
      arbiterProfileId: syncField("arbiterProfileId", next.arbiterProfileId),
      arbiterSystemPrompt: syncField("arbiterSystemPrompt", next.arbiterSystemPrompt),
      arbiterRetortPrompt: syncField("arbiterRetortPrompt", next.arbiterRetortPrompt),
      ttsVoice: syncField("ttsVoice", next.ttsVoice),
      bargeIn: syncField("bargeIn", next.bargeIn),
      noiseSuppression: syncField("noiseSuppression", next.noiseSuppression),
      noiseSuppressionDb: syncField("noiseSuppressionDb", next.noiseSuppressionDb),
      micSensitivityDb: syncField("micSensitivityDb", next.micSensitivityDb),
      fragmentSilenceMs: syncField("fragmentSilenceMs", next.fragmentSilenceMs),
      sendSilenceMs: syncField("sendSilenceMs", next.sendSilenceMs),
      ttsPhraseLimitRunes: syncField("ttsPhraseLimitRunes", next.ttsPhraseLimitRunes),
      preserveThinking: syncField("preserveThinking", next.preserveThinking),
      microphoneEnabled: syncField("microphoneEnabled", next.microphoneEnabled),
      lilyVoiceEnabled: syncField("lilyVoiceEnabled", next.lilyVoiceEnabled),
      playbackVolume: syncField("playbackVolume", next.playbackVolume),
      audioInputDevice: syncField("audioInputDevice", next.audioInputDevice),
      audioOutputDevice: syncField("audioOutputDevice", next.audioOutputDevice),
    },
    edited: nextEdited,
  };
}

export function validateTTSVoice(raw: string): string | null {
  return [...raw.trim()].length > MAX_TTS_VOICE_LENGTH
    ? `At most ${MAX_TTS_VOICE_LENGTH} characters`
    : null;
}

export function validateArbiterPrompt(raw: string): string | null {
  return [...raw].length > MAX_ARBITER_PROMPT_LENGTH
    ? `At most ${MAX_ARBITER_PROMPT_LENGTH} characters`
    : null;
}

export interface DictationDelayErrors {
  fragmentSilenceError: string | null;
  sendSilenceError: string | null;
}

function delayMsError(value: number, min: number, max: number): string | null {
  if (!Number.isSafeInteger(value) || value < min) {
    return "Enter a whole number of milliseconds (1 or more)";
  }
  if (value > max) {
    return `At most ${max} ms`;
  }
  return null;
}

export function validateDictationDelays(
  fragmentSilenceMs: number,
  sendSilenceMs: number,
): DictationDelayErrors {
  const fragmentSilenceError = delayMsError(
    fragmentSilenceMs,
    MIN_FRAGMENT_SILENCE_MS,
    MAX_FRAGMENT_SILENCE_MS,
  );
  const sendError = delayMsError(sendSilenceMs, MIN_SEND_SILENCE_MS, MAX_SEND_SILENCE_MS);
  const sendSilenceError =
    sendError ??
    (fragmentSilenceError === null && sendSilenceMs < fragmentSilenceMs
      ? `Must be at least the fragment pause (${fragmentSilenceMs} ms)`
      : null);
  return { fragmentSilenceError, sendSilenceError };
}
