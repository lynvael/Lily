import { useMemo } from "react";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "../../../shared/ui/card";
import { Input } from "../../../shared/ui/input";
import { Label } from "../../../shared/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "../../../shared/ui/select";
import { Slider } from "../../../shared/ui/slider";
import { Switch } from "../../../shared/ui/switch";
import type { ProfilesSnapshot } from "../../../shared/api/backend";
import {
  DEFAULT_TTS_PHRASE_LIMIT_RUNES,
  MAX_TTS_PHRASE_LIMIT_RUNES,
  MAX_TTS_VOICE_LENGTH,
  MIN_TTS_PHRASE_LIMIT_RUNES,
  TTS_PHRASE_LIMIT_STEP_RUNES,
} from "../../../shared/api/defaults";
import { useSettingsStore } from "../../../entities/settings";
import { useVoiceStore } from "../../../entities/voice";
import { ProfilesEmptyHint } from "../ProfilesEmptyHint";
import {
  validateTTSVoice,
  type DraftValues,
  type UpdateDraftField,
} from "../settingsDraft";

/** Radix Select rejects empty item values: use a sentinel for "not selected". */
const NONE_VALUE = "__none__";

interface VoiceSettingsSectionProps {
  draft: DraftValues;
  updateField: UpdateDraftField;
  ttsVoiceError: string | null;
  profilesSnapshot: ProfilesSnapshot | null;
  profilesLoading: boolean;
  onOpenProfiles: () => void;
}

export function VoiceSettingsSection({
  draft,
  updateField,
  ttsVoiceError,
  profilesSnapshot,
  profilesLoading,
  onOpenProfiles,
}: VoiceSettingsSectionProps) {
  const selectSTTProfile = useSettingsStore((state) => state.selectSTTProfile);
  const selectTTSProfile = useSettingsStore((state) => state.selectTTSProfile);
  const updateTTSVoice = useSettingsStore((state) => state.updateTTSVoice);
  const updateNoiseSuppression = useSettingsStore((state) => state.updateNoiseSuppression);
  const updateNoiseSuppressionDb = useSettingsStore(
    (state) => state.updateNoiseSuppressionDb,
  );
  const updateTTSPhraseLimitRunes = useSettingsStore(
    (state) => state.updateTTSPhraseLimitRunes,
  );
  const updateMicrophoneEnabled = useSettingsStore(
    (state) => state.updateMicrophoneEnabled,
  );
  const updateLilyVoiceEnabled = useSettingsStore((state) => state.updateLilyVoiceEnabled);

  const sttProfiles = useMemo(
    () => profilesSnapshot?.profiles.filter((profile) => profile.type === "stt") ?? [],
    [profilesSnapshot],
  );
  const ttsProfiles = useMemo(
    () => profilesSnapshot?.profiles.filter((profile) => profile.type === "tts") ?? [],
    [profilesSnapshot],
  );

  const onSttProfileChange = (value: string): void => {
    const id = value === NONE_VALUE ? "" : value;
    updateField("sttProfile", id);
    selectSTTProfile(id);
  };

  const onTtsProfileChange = (value: string): void => {
    const id = value === NONE_VALUE ? "" : value;
    updateField("ttsProfile", id);
    selectTTSProfile(id);
  };

  const onTtsVoiceChange = (value: string): void => {
    updateField("ttsVoice", value);
    if (validateTTSVoice(value) === null) {
      updateTTSVoice(value);
    }
  };

  const onNoiseSuppressionChange = (checked: boolean): void => {
    updateField("noiseSuppression", checked);
    updateNoiseSuppression(checked);
  };

  const onNoiseSuppressionDbChange = (values: number[]): void => {
    const db = values[0] ?? 0;
    updateField("noiseSuppressionDb", db);
    updateNoiseSuppressionDb(db);
  };

  const onTtsPhraseLimitRunesChange = (values: number[]): void => {
    const runes = values[0] ?? DEFAULT_TTS_PHRASE_LIMIT_RUNES;
    updateField("ttsPhraseLimitRunes", runes);
    updateTTSPhraseLimitRunes(runes);
  };

  const onMicrophoneChange = (checked: boolean): void => {
    updateField("microphoneEnabled", checked);
    updateMicrophoneEnabled(checked);
    const voice = useVoiceStore.getState();
    if (
      !checked &&
      voice.available &&
      (voice.micEnabled || voice.micDesired || voice.pendingIntentDirection !== null)
    ) {
      // Stop active or connecting capture without waiting for persistence; a failed save stays in the footer and Retry reconciles.
      void voice.disableMic();
    }
  };

  const onLilyVoiceChange = (checked: boolean): void => {
    updateField("lilyVoiceEnabled", checked);
    updateLilyVoiceEnabled(checked);
    if (!checked) {
      const playbackMessageId = useVoiceStore.getState().playbackMessageId;
      if (playbackMessageId) {
        // Stop playback without waiting for persistence; a failed save stays in the footer and Retry reconciles.
        void useVoiceStore.getState().stopPlayback(playbackMessageId);
      }
    }
  };

  return (
    <>
      <Card>
        <CardHeader>
          <CardTitle>Voice controls</CardTitle>
          <CardDescription>
            Independent switches for voice input and spoken replies.
          </CardDescription>
        </CardHeader>

        <CardContent className="flex flex-col gap-5">
          <div className="flex items-start justify-between gap-4">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="microphone-enabled">Microphone</Label>
              <p id="microphone-enabled-hint" className="text-xs text-muted-foreground">
                For voice input. When off, the microphone button and input level meter are
                removed.
              </p>
            </div>
            <Switch
              id="microphone-enabled"
              checked={draft.microphoneEnabled}
              onCheckedChange={onMicrophoneChange}
              aria-describedby="microphone-enabled-hint"
              className="mt-0.5"
            />
          </div>

          <div className="flex items-start justify-between gap-4">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="lily-voice-enabled">Lily&apos;s voice</Label>
              <p id="lily-voice-enabled-hint" className="text-xs text-muted-foreground">
                For speaking replies aloud. Voice input keeps working when off.
              </p>
            </div>
            <Switch
              id="lily-voice-enabled"
              checked={draft.lilyVoiceEnabled}
              onCheckedChange={onLilyVoiceChange}
              aria-describedby="lily-voice-enabled-hint"
              className="mt-0.5"
            />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Speech</CardTitle>
          <CardDescription>
            Speech recognition and speech synthesis. Changes apply to the next voice
            turn.
          </CardDescription>
        </CardHeader>

        <CardContent className="flex flex-col gap-5">
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-2">
              <Label htmlFor="stt-profile">STT profile</Label>
              <Select
                value={draft.sttProfile || NONE_VALUE}
                onValueChange={onSttProfileChange}
              >
                <SelectTrigger id="stt-profile" className="w-full">
                  <SelectValue placeholder="None" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE_VALUE}>None (not selected)</SelectItem>
                  {sttProfiles.map((profile) => (
                    <SelectItem key={profile.id} value={profile.id}>
                      <span className="flex items-center gap-2">
                        <span>{profile.model || profile.id}</span>
                        {profile.endpoint && (
                          <span className="text-xs text-muted-foreground">
                            {profile.endpoint}
                          </span>
                        )}
                      </span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {sttProfiles.length === 0 && (
                <ProfilesEmptyHint
                  loading={profilesLoading}
                  onOpenProfiles={onOpenProfiles}
                />
              )}
            </div>

            <div className="flex flex-col gap-2">
              <Label htmlFor="tts-profile">TTS profile</Label>
              <Select
                value={draft.ttsProfile || NONE_VALUE}
                onValueChange={onTtsProfileChange}
              >
                <SelectTrigger id="tts-profile" className="w-full">
                  <SelectValue placeholder="None" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE_VALUE}>None (not selected)</SelectItem>
                  {ttsProfiles.map((profile) => (
                    <SelectItem key={profile.id} value={profile.id}>
                      <span className="flex items-center gap-2">
                        <span>{profile.model || profile.id}</span>
                        {profile.endpoint && (
                          <span className="text-xs text-muted-foreground">
                            {profile.endpoint}
                          </span>
                        )}
                      </span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {ttsProfiles.length === 0 && (
                <ProfilesEmptyHint
                  loading={profilesLoading}
                  onOpenProfiles={onOpenProfiles}
                />
              )}
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="tts-voice">TTS voice</Label>
            <Input
              id="tts-voice"
              value={draft.ttsVoice}
              maxLength={MAX_TTS_VOICE_LENGTH}
              onChange={(event) => onTtsVoiceChange(event.target.value)}
              aria-invalid={ttsVoiceError ? true : undefined}
              aria-describedby={ttsVoiceError ? "tts-voice-error" : "tts-voice-hint"}
              placeholder="Engine default"
            />
            {ttsVoiceError ? (
              <p id="tts-voice-error" className="text-xs text-destructive">
                {ttsVoiceError}
              </p>
            ) : (
              <p id="tts-voice-hint" className="text-xs text-muted-foreground">
                Free-text voice name for the TTS provider; leave empty to use the engine
                or profile default.
              </p>
            )}
          </div>

          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-4">
              <Label id="tts-phrase-limit-label" htmlFor="tts-phrase-limit">
                Phrase length limit
              </Label>
              <span className="text-sm text-muted-foreground tabular-nums">
                {draft.ttsPhraseLimitRunes} characters
              </span>
            </div>
            <Slider
              id="tts-phrase-limit"
              aria-labelledby="tts-phrase-limit-label"
              aria-describedby="tts-phrase-limit-hint"
              min={MIN_TTS_PHRASE_LIMIT_RUNES}
              max={MAX_TTS_PHRASE_LIMIT_RUNES}
              step={TTS_PHRASE_LIMIT_STEP_RUNES}
              value={[draft.ttsPhraseLimitRunes]}
              onValueChange={onTtsPhraseLimitRunesChange}
            />
            <p id="tts-phrase-limit-hint" className="text-xs text-muted-foreground">
              Soft limit: Lily waits until at least this many characters of a reply are
              buffered, then speaks up to the next sentence boundary. Lower speaks sooner
              in shorter phrases; higher gives longer phrases with more delay. Applies
              from the next reply.
            </p>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Noise suppression</CardTitle>
          <CardDescription>
            Reduces background noise and Lily&apos;s residual echo on the microphone
            input. Changes apply live.
          </CardDescription>
        </CardHeader>

        <CardContent className="flex flex-col gap-5">
          <div className="flex items-start justify-between gap-4">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="noise-suppression">Noise suppression</Label>
              <p id="noise-suppression-hint" className="text-xs text-muted-foreground">
                Suppresses background noise and Lily&apos;s residual echo from the
                microphone.
              </p>
            </div>
            <Switch
              id="noise-suppression"
              checked={draft.noiseSuppression}
              onCheckedChange={onNoiseSuppressionChange}
              aria-describedby="noise-suppression-hint"
              className="mt-0.5"
            />
          </div>

          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-4">
              <Label id="noise-suppression-db-label" htmlFor="noise-suppression-db">
                Noise suppression level
              </Label>
              <span className="text-sm text-muted-foreground tabular-nums">
                {draft.noiseSuppressionDb} dB
              </span>
            </div>
            <Slider
              id="noise-suppression-db"
              aria-labelledby="noise-suppression-db-label"
              min={0}
              max={40}
              step={1}
              value={[draft.noiseSuppressionDb]}
              onValueChange={onNoiseSuppressionDbChange}
              disabled={!draft.noiseSuppression}
            />
            <p className="text-xs text-muted-foreground">
              Maximum attenuation 0–40 dB; higher values suppress more but may make
              interrupting harder.
            </p>
          </div>
        </CardContent>
      </Card>
    </>
  );
}
