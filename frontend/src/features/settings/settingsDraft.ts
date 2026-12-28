import type { ProfilesSnapshot, Settings } from "../../lib/backend";
// Explicit .ts extensions keep this pure module importable by node:test.
import {
  DEFAULT_BARGE_IN,
  DEFAULT_LILY_VOICE_ENABLED,
  DEFAULT_MICROPHONE_ENABLED,
  DEFAULT_NOISE_SUPPRESSION,
  DEFAULT_NOISE_SUPPRESSION_DB,
  DEFAULT_PRESERVE_THINKING,
  DEFAULT_TTS_PHRASE_LIMIT_RUNES,
  MAX_ARBITER_PROMPT_LENGTH,
  MAX_TTS_VOICE_LENGTH,
} from "../../lib/defaults.ts";
import { mergeDraftField, type DraftEdit } from "../../stores/settingsSave.ts";
import {
  draftFromParams,
  draftsEqual,
  emptyParamsDraft,
  type ParamsDraft,
} from "./sampling.ts";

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

export function contextWindowFor(
  snapshot: ProfilesSnapshot | null,
  profileId: string,
): number {
  const profile = snapshot?.profiles.find(
    (item) => item.type === "llm" && item.id === profileId,
  );
  const raw = profile?.params?.context_window;
  return typeof raw === "number" && Number.isFinite(raw) && raw > 0 ? Math.floor(raw) : 0;
}
