import { useMemo } from "react";
import { ChevronDown } from "lucide-react";
import { Button } from "../../components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "../../components/ui/card";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "../../components/ui/collapsible";
import { Input } from "../../components/ui/input";
import { Label } from "../../components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "../../components/ui/select";
import { Slider } from "../../components/ui/slider";
import { Switch } from "../../components/ui/switch";
import { Textarea } from "../../components/ui/textarea";
import type { ProfilesSnapshot } from "../../lib/backend";
import {
  DEFAULT_TTS_PHRASE_LIMIT_RUNES,
  MAX_ARBITER_PROMPT_LENGTH,
  MAX_TTS_PHRASE_LIMIT_RUNES,
  MAX_TTS_VOICE_LENGTH,
  MIN_TTS_PHRASE_LIMIT_RUNES,
  TTS_PHRASE_LIMIT_STEP_RUNES,
} from "../../lib/defaults";
import { useSettingsStore } from "../../stores/settingsStore";
import { ProfilesEmptyHint } from "./ProfilesEmptyHint";
import {
  validateArbiterPrompt,
  validateTTSVoice,
  type DraftValues,
  type UpdateDraftField,
} from "./settingsDraft";

/** Radix Select rejects empty item values: use a sentinel for "not selected". */
const NONE_VALUE = "__none__";

interface VoiceSettingsSectionProps {
  draft: DraftValues;
  updateField: UpdateDraftField;
  ttsVoiceError: string | null;
  arbiterPromptError: string | null;
  arbiterRetortPromptError: string | null;
  profilesSnapshot: ProfilesSnapshot | null;
  profilesLoading: boolean;
  onOpenProfiles: () => void;
  promptsOpen: boolean;
  onPromptsOpenChange: (open: boolean) => void;
  arbiterDefaultPrompt: string;
  arbiterRetortDefaultPrompt: string;
}

export function VoiceSettingsSection({
  draft,
  updateField,
  ttsVoiceError,
  arbiterPromptError,
  arbiterRetortPromptError,
  profilesSnapshot,
  profilesLoading,
  onOpenProfiles,
  promptsOpen,
  onPromptsOpenChange,
  arbiterDefaultPrompt,
  arbiterRetortDefaultPrompt,
}: VoiceSettingsSectionProps) {
  const selectSTTProfile = useSettingsStore((state) => state.selectSTTProfile);
  const selectTTSProfile = useSettingsStore((state) => state.selectTTSProfile);
  const selectArbiterProfile = useSettingsStore((state) => state.selectArbiterProfile);
  const updateArbiterSystemPrompt = useSettingsStore(
    (state) => state.updateArbiterSystemPrompt,
  );
  const updateArbiterRetortPrompt = useSettingsStore(
    (state) => state.updateArbiterRetortPrompt,
  );
  const updateTTSVoice = useSettingsStore((state) => state.updateTTSVoice);
  const updateBargeIn = useSettingsStore((state) => state.updateBargeIn);
  const updateNoiseSuppression = useSettingsStore((state) => state.updateNoiseSuppression);
  const updateNoiseSuppressionDb = useSettingsStore(
    (state) => state.updateNoiseSuppressionDb,
  );
  const updateTTSPhraseLimitRunes = useSettingsStore(
    (state) => state.updateTTSPhraseLimitRunes,
  );

  const sttProfiles = useMemo(
    () => profilesSnapshot?.profiles.filter((profile) => profile.type === "stt") ?? [],
    [profilesSnapshot],
  );
  const ttsProfiles = useMemo(
    () => profilesSnapshot?.profiles.filter((profile) => profile.type === "tts") ?? [],
    [profilesSnapshot],
  );
  const decisionProfiles = useMemo(
    () => profilesSnapshot?.profiles.filter((profile) => profile.type === "decision") ?? [],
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

  const onArbiterProfileChange = (value: string): void => {
    const id = value === NONE_VALUE ? "" : value;
    updateField("arbiterProfileId", id);
    selectArbiterProfile(id);
  };

  const onArbiterSystemPromptChange = (value: string): void => {
    updateField("arbiterSystemPrompt", value);
    if (validateArbiterPrompt(value) === null) {
      updateArbiterSystemPrompt(value);
    }
  };

  const onResetArbiterPrompt = (): void => {
    updateField("arbiterSystemPrompt", "");
    updateArbiterSystemPrompt("");
  };

  const onArbiterRetortPromptChange = (value: string): void => {
    updateField("arbiterRetortPrompt", value);
    if (validateArbiterPrompt(value) === null) {
      updateArbiterRetortPrompt(value);
    }
  };

  const onResetArbiterRetortPrompt = (): void => {
    updateField("arbiterRetortPrompt", "");
    updateArbiterRetortPrompt("");
  };

  const onTtsVoiceChange = (value: string): void => {
    updateField("ttsVoice", value);
    if (validateTTSVoice(value) === null) {
      updateTTSVoice(value);
    }
  };

  const onBargeInChange = (checked: boolean): void => {
    updateField("bargeIn", checked);
    updateBargeIn(checked);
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

  return (
    <>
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
          <CardTitle>Interaction</CardTitle>
          <CardDescription>
            Voice barge-in, noise suppression and the interruption decision model.
          </CardDescription>
        </CardHeader>

        <CardContent className="flex flex-col gap-5">
          <div className="flex items-start justify-between gap-4">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="barge-in">Voice barge-in (hands-free)</Label>
              <p id="barge-in-hint" className="text-xs text-muted-foreground">
                Lets you interrupt Lily while she is speaking — works with speakers or
                headphones. Lily cancels her own voice from the microphone; turn off for
                half-duplex if she still interrupts herself. A headset&apos;s hardware
                mute switch isn&apos;t visible to Lily, so barge-in cannot work while
                muted.
              </p>
            </div>
            <Switch
              id="barge-in"
              checked={draft.bargeIn}
              onCheckedChange={onBargeInChange}
              aria-describedby="barge-in-hint"
              className="mt-0.5"
            />
          </div>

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

          <div className="flex flex-col gap-2">
            <Label htmlFor="arbiter-profile">Decision model (interruption arbiter)</Label>
            <Select
              value={draft.arbiterProfileId || NONE_VALUE}
              onValueChange={onArbiterProfileChange}
            >
              <SelectTrigger id="arbiter-profile" className="w-full">
                <SelectValue placeholder="None" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE_VALUE}>
                  None (no arbiter; yield immediately)
                </SelectItem>
                {decisionProfiles.map((profile) => (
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
            {decisionProfiles.length === 0 && (
              <ProfilesEmptyHint
                loading={profilesLoading}
                onOpenProfiles={onOpenProfiles}
              />
            )}
            <p className="text-xs text-muted-foreground">
              Optional decision model that picks yield, continue or retort when you speak
              during playback; retort replies are written by the main LLM with the retort
              prompt under &ldquo;Decision and retort prompts (advanced)&rdquo;. Empty =
              Lily yields immediately. Used when voice barge-in is on.
            </p>
          </div>

          <Collapsible open={promptsOpen} onOpenChange={onPromptsOpenChange}>
            <CollapsibleTrigger asChild>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="w-full justify-between"
              >
                Decision and retort prompts (advanced)
                <ChevronDown
                  className={
                    promptsOpen
                      ? "rotate-180 transition-transform"
                      : "transition-transform"
                  }
                  aria-hidden
                />
              </Button>
            </CollapsibleTrigger>
            <CollapsibleContent className="flex flex-col gap-5 pt-4">
              <div className="flex flex-col gap-2">
                <Label id="arbiter-default-prompt-label">Built-in decision prompt</Label>
                <pre
                  aria-labelledby="arbiter-default-prompt-label"
                  className="max-h-48 overflow-y-auto rounded-md border bg-muted/30 p-3 font-mono text-xs whitespace-pre-wrap text-muted-foreground"
                >
                  {arbiterDefaultPrompt ||
                    "Built-in prompt is provided by the backend."}
                </pre>
              </div>

              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between gap-4">
                  <Label htmlFor="arbiter-system-prompt">
                    Custom decision prompt (replaces built-in)
                  </Label>
                  <Button
                    type="button"
                    variant="outline"
                    size="xs"
                    onClick={onResetArbiterPrompt}
                    disabled={draft.arbiterSystemPrompt === ""}
                  >
                    Reset to default
                  </Button>
                </div>
                <Textarea
                  id="arbiter-system-prompt"
                  value={draft.arbiterSystemPrompt}
                  onChange={(event) =>
                    onArbiterSystemPromptChange(event.target.value)
                  }
                  placeholder="Leave empty to use the built-in prompt shown above"
                  maxLength={MAX_ARBITER_PROMPT_LENGTH}
                  rows={3}
                  aria-invalid={arbiterPromptError ? true : undefined}
                  aria-describedby={
                    arbiterPromptError
                      ? "arbiter-system-prompt-error"
                      : "arbiter-system-prompt-hint"
                  }
                />
                {arbiterPromptError ? (
                  <p id="arbiter-system-prompt-error" className="text-xs text-destructive">
                    {arbiterPromptError}
                  </p>
                ) : (
                  <p
                    id="arbiter-system-prompt-hint"
                    className="text-xs text-muted-foreground"
                  >
                    Outcome choices yield / continue / retort stay fixed; custom text
                    replaces the built-in prompt. Only used when a decision model is
                    selected.
                  </p>
                )}
              </div>

              <div className="flex flex-col gap-2">
                <Label id="arbiter-retort-default-prompt-label">
                  Built-in retort prompt
                </Label>
                <pre
                  aria-labelledby="arbiter-retort-default-prompt-label"
                  className="max-h-48 overflow-y-auto rounded-md border bg-muted/30 p-3 font-mono text-xs whitespace-pre-wrap text-muted-foreground"
                >
                  {arbiterRetortDefaultPrompt ||
                    "Built-in retort prompt is provided by the backend."}
                </pre>
              </div>

              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between gap-4">
                  <Label htmlFor="arbiter-retort-prompt">
                    Custom retort prompt (appended to the main LLM system prompt for
                    retort replies)
                  </Label>
                  <Button
                    type="button"
                    variant="outline"
                    size="xs"
                    onClick={onResetArbiterRetortPrompt}
                    disabled={draft.arbiterRetortPrompt === ""}
                  >
                    Reset to default
                  </Button>
                </div>
                <Textarea
                  id="arbiter-retort-prompt"
                  value={draft.arbiterRetortPrompt}
                  onChange={(event) =>
                    onArbiterRetortPromptChange(event.target.value)
                  }
                  placeholder="Leave empty to use the built-in prompt shown above"
                  maxLength={MAX_ARBITER_PROMPT_LENGTH}
                  rows={3}
                  aria-invalid={arbiterRetortPromptError ? true : undefined}
                  aria-describedby={
                    arbiterRetortPromptError
                      ? "arbiter-retort-prompt-error"
                      : "arbiter-retort-prompt-hint"
                  }
                />
                {arbiterRetortPromptError ? (
                  <p id="arbiter-retort-prompt-error" className="text-xs text-destructive">
                    {arbiterRetortPromptError}
                  </p>
                ) : (
                  <p
                    id="arbiter-retort-prompt-hint"
                    className="text-xs text-muted-foreground"
                  >
                    Used only for retort replies; yield replies use no instruction and
                    continue replies are queued. The prompt is transient and is not
                    stored in the conversation.
                  </p>
                )}
              </div>
            </CollapsibleContent>
          </Collapsible>
        </CardContent>
      </Card>
    </>
  );
}
