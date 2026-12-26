import { useEffect, useMemo, useRef, useState } from "react";
import { Check, ChevronDown, Loader2 } from "lucide-react";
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from "../../components/ui/tabs";
import { Textarea } from "../../components/ui/textarea";
import type { Settings, UpdateDefaultModelArgs } from "../../lib/backend";
import {
  DEFAULT_NOISE_SUPPRESSION,
  DEFAULT_NOISE_SUPPRESSION_DB,
  DEFAULT_PRESERVE_THINKING,
  DEFAULT_TTS_PHRASE_LIMIT_RUNES,
  MAX_ARBITER_PROMPT_LENGTH,
  MAX_TTS_PHRASE_LIMIT_RUNES,
  MAX_TTS_VOICE_LENGTH,
  MIN_TTS_PHRASE_LIMIT_RUNES,
  TTS_PHRASE_LIMIT_STEP_RUNES,
} from "../../lib/defaults";
import { useProfilesStore } from "../../stores/profilesStore";
import { useSettingsStore } from "../../stores/settingsStore";
import { useVoiceStore } from "../../stores/voiceStore";
import { AudioSettingsSection } from "./AudioSettingsSection";
import { EngineProfilesCard } from "./EngineProfilesCard";
import {
  buildUpdateParams,
  draftFromParams,
  draftsEqual,
  emptyParamsDraft,
  MAX_STOP_SEQUENCES,
  PARAM_FIELDS,
  validateParamsDraft,
  type ParamsDraft,
} from "./sampling";

/** Radix Select rejects empty item values: use a sentinel for "not selected". */
const NONE_VALUE = "__none__";

type SettingsTab = "model" | "audio" | "voice" | "profiles";

function validateTTSVoice(raw: string): string | null {
  return [...raw.trim()].length > MAX_TTS_VOICE_LENGTH
    ? `At most ${MAX_TTS_VOICE_LENGTH} characters`
    : null;
}

function validateArbiterPrompt(raw: string): string | null {
  return [...raw].length > MAX_ARBITER_PROMPT_LENGTH
    ? `At most ${MAX_ARBITER_PROMPT_LENGTH} characters`
    : null;
}

function TabErrorDot() {
  return (
    <>
      <span className="size-1.5 rounded-full bg-destructive" aria-hidden />
      <span className="sr-only">(has validation errors)</span>
    </>
  );
}

function ProfilesEmptyHint({
  loading,
  onOpenProfiles,
}: {
  loading: boolean;
  onOpenProfiles: () => void;
}) {
  if (loading) {
    return <p className="text-xs text-muted-foreground">Loading profiles…</p>;
  }
  return (
    <p className="text-xs text-muted-foreground">
      No profiles configured —{" "}
      <button
        type="button"
        onClick={onOpenProfiles}
        className="font-medium text-foreground underline underline-offset-2 hover:text-primary"
      >
        open Engine profiles
      </button>
    </p>
  );
}

export function SettingsScreen() {
  const settings = useSettingsStore((state) => state.settings);
  const loading = useSettingsStore((state) => state.loading);
  const saving = useSettingsStore((state) => state.saving);
  const pending = useSettingsStore((state) => state.pending);
  const error = useSettingsStore((state) => state.error);
  const lastSavedAt = useSettingsStore((state) => state.lastSavedAt);
  const load = useSettingsStore((state) => state.load);
  const updateDefaultModel = useSettingsStore((state) => state.updateDefaultModel);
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
  const updatePreserveThinking = useSettingsStore(
    (state) => state.updatePreserveThinking,
  );
  const updatePlaybackVolume = useSettingsStore((state) => state.updatePlaybackVolume);
  const updateAudioInputDevice = useSettingsStore((state) => state.updateAudioInputDevice);
  const updateAudioOutputDevice = useSettingsStore((state) => state.updateAudioOutputDevice);
  const retrySave = useSettingsStore((state) => state.retrySave);
  const flushPending = useSettingsStore((state) => state.flushPending);
  const dismissError = useSettingsStore((state) => state.dismissError);

  const profilesSnapshot = useProfilesStore((state) => state.snapshot);
  const profilesLoading = useProfilesStore((state) => state.loading);

  const [tab, setTab] = useState<SettingsTab>("model");
  const [promptsOpen, setPromptsOpen] = useState(false);
  const [llmProfileId, setLlmProfileId] = useState("");
  const [systemPrompt, setSystemPrompt] = useState("");
  const [params, setParams] = useState<ParamsDraft>(emptyParamsDraft);
  const [sttProfile, setSttProfile] = useState("");
  const [ttsProfile, setTtsProfile] = useState("");
  const [arbiterProfileId, setArbiterProfileId] = useState("");
  const [arbiterSystemPrompt, setArbiterSystemPrompt] = useState("");
  const [arbiterRetortPrompt, setArbiterRetortPrompt] = useState("");
  const [ttsVoice, setTtsVoice] = useState("");
  const [bargeIn, setBargeIn] = useState(false);
  const [noiseSuppression, setNoiseSuppression] = useState(DEFAULT_NOISE_SUPPRESSION);
  const [noiseSuppressionDb, setNoiseSuppressionDb] = useState(
    DEFAULT_NOISE_SUPPRESSION_DB,
  );
  const [ttsPhraseLimitRunes, setTtsPhraseLimitRunes] = useState(
    DEFAULT_TTS_PHRASE_LIMIT_RUNES,
  );
  const [preserveThinking, setPreserveThinking] = useState(DEFAULT_PRESERVE_THINKING);
  const [playbackVolume, setPlaybackVolume] = useState(1);
  const [audioInputDevice, setAudioInputDevice] = useState("");
  const [audioOutputDevice, setAudioOutputDevice] = useState("");

  const lastSyncedRef = useRef<Settings | null>(null);

  useEffect(() => {
    void load();
  }, [load]);

  // Leaving Settings must not lose a debounced edit: flush immediately
  // (fire-and-forget, without blocking navigation or the UI).
  useEffect(() => {
    const onBeforeUnload = (): void => {
      void flushPending();
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => {
      window.removeEventListener("beforeunload", onBeforeUnload);
      void flushPending();
    };
  }, [flushPending]);

  // Sync fields with loaded/saved settings without overwriting values the user
  // has edited since the previous server snapshot (autosave can be in flight).
  useEffect(() => {
    if (!settings) {
      return;
    }
    const previous = lastSyncedRef.current;
    lastSyncedRef.current = settings;
    const saved = settings.defaultModel;

    setLlmProfileId((current) =>
      !previous || current === previous.defaultModel.llmProfileId
        ? saved.llmProfileId
        : current,
    );
    setSystemPrompt((current) =>
      !previous || current === previous.defaultModel.systemPrompt
        ? saved.systemPrompt
        : current,
    );
    setParams((current) =>
      !previous || draftsEqual(current, draftFromParams(previous.defaultModel.params))
        ? draftFromParams(saved.params)
        : current,
    );
    setSttProfile((current) =>
      !previous || current === previous.sttProfile ? settings.sttProfile : current,
    );
    setTtsProfile((current) =>
      !previous || current === previous.ttsProfile ? settings.ttsProfile : current,
    );
    setArbiterProfileId((current) =>
      !previous || current === previous.arbiterProfileId ? settings.arbiterProfileId : current,
    );
    setArbiterSystemPrompt((current) =>
      !previous || current === previous.arbiterSystemPrompt
        ? settings.arbiterSystemPrompt
        : current,
    );
    setArbiterRetortPrompt((current) =>
      !previous || current === previous.arbiterRetortPrompt
        ? settings.arbiterRetortPrompt
        : current,
    );
    setTtsVoice((current) =>
      !previous || current === previous.ttsVoice ? settings.ttsVoice : current,
    );
    setBargeIn((current) =>
      !previous || current === previous.bargeIn ? settings.bargeIn : current,
    );
    setNoiseSuppression((current) =>
      !previous || current === previous.noiseSuppression
        ? settings.noiseSuppression
        : current,
    );
    setNoiseSuppressionDb((current) =>
      !previous || current === previous.noiseSuppressionDb
        ? settings.noiseSuppressionDb
        : current,
    );
    setTtsPhraseLimitRunes((current) =>
      !previous || current === previous.ttsPhraseLimitRunes
        ? settings.ttsPhraseLimitRunes
        : current,
    );
    setPreserveThinking((current) =>
      !previous || current === previous.preserveThinking
        ? settings.preserveThinking
        : current,
    );
    setPlaybackVolume((current) =>
      !previous || current === previous.playbackVolume ? settings.playbackVolume : current,
    );
    setAudioInputDevice((current) =>
      !previous || current === previous.audioInputDevice
        ? settings.audioInputDevice
        : current,
    );
    setAudioOutputDevice((current) =>
      !previous || current === previous.audioOutputDevice
        ? settings.audioOutputDevice
        : current,
    );
  }, [settings]);

  const llmProfiles = useMemo(
    () => profilesSnapshot?.profiles.filter((profile) => profile.type === "llm") ?? [],
    [profilesSnapshot],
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

  const contextWindowFor = (profileId: string): number => {
    const profile = profilesSnapshot?.profiles.find(
      (item) => item.type === "llm" && item.id === profileId,
    );
    const raw = profile?.params?.context_window;
    return typeof raw === "number" && Number.isFinite(raw) && raw > 0 ? Math.floor(raw) : 0;
  };

  const contextWindow = useMemo(() => {
    const profile = profilesSnapshot?.profiles.find(
      (item) => item.type === "llm" && item.id === llmProfileId,
    );
    const raw = profile?.params?.context_window;
    return typeof raw === "number" && Number.isFinite(raw) && raw > 0 ? Math.floor(raw) : 0;
  }, [profilesSnapshot, llmProfileId]);

  const validationErrors = useMemo(
    () => validateParamsDraft(params, contextWindow),
    [params, contextWindow],
  );
  const isValid = Object.keys(validationErrors).length === 0;
  const ttsVoiceError = useMemo(() => validateTTSVoice(ttsVoice), [ttsVoice]);
  const arbiterPromptError = useMemo(
    () => validateArbiterPrompt(arbiterSystemPrompt),
    [arbiterSystemPrompt],
  );
  const arbiterRetortPromptError = useMemo(
    () => validateArbiterPrompt(arbiterRetortPrompt),
    [arbiterRetortPrompt],
  );

  const openProfilesTab = (): void => setTab("profiles");

  const enqueueDefaultModel = (next: {
    llmProfileId: string;
    systemPrompt: string;
    params: ParamsDraft;
  }): void => {
    // Invalid values are not sent: inline errors stay visible and the last
    // saved values remain in effect.
    if (
      !next.llmProfileId ||
      Object.keys(validateParamsDraft(next.params, contextWindowFor(next.llmProfileId)))
        .length > 0
    ) {
      return;
    }
    const args: UpdateDefaultModelArgs = {
      llmProfileId: next.llmProfileId,
      systemPrompt: next.systemPrompt,
      params: buildUpdateParams(next.params),
    };
    updateDefaultModel(args);
  };

  const onLlmProfileChange = (value: string): void => {
    setLlmProfileId(value);
    enqueueDefaultModel({ llmProfileId: value, systemPrompt, params });
  };

  const onSystemPromptChange = (value: string): void => {
    setSystemPrompt(value);
    enqueueDefaultModel({ llmProfileId, systemPrompt: value, params });
  };

  const onParamsChange = (next: ParamsDraft): void => {
    setParams(next);
    enqueueDefaultModel({ llmProfileId, systemPrompt, params: next });
  };

  const onSttProfileChange = (value: string): void => {
    const id = value === NONE_VALUE ? "" : value;
    setSttProfile(id);
    selectSTTProfile(id);
  };

  const onTtsProfileChange = (value: string): void => {
    const id = value === NONE_VALUE ? "" : value;
    setTtsProfile(id);
    selectTTSProfile(id);
  };

  const onArbiterProfileChange = (value: string): void => {
    const id = value === NONE_VALUE ? "" : value;
    setArbiterProfileId(id);
    selectArbiterProfile(id);
  };

  const onArbiterSystemPromptChange = (value: string): void => {
    setArbiterSystemPrompt(value);
    if (validateArbiterPrompt(value) === null) {
      updateArbiterSystemPrompt(value);
    }
  };

  const onResetArbiterPrompt = (): void => {
    setArbiterSystemPrompt("");
    updateArbiterSystemPrompt("");
  };

  const onArbiterRetortPromptChange = (value: string): void => {
    setArbiterRetortPrompt(value);
    if (validateArbiterPrompt(value) === null) {
      updateArbiterRetortPrompt(value);
    }
  };

  const onResetArbiterRetortPrompt = (): void => {
    setArbiterRetortPrompt("");
    updateArbiterRetortPrompt("");
  };

  const onTtsVoiceChange = (value: string): void => {
    setTtsVoice(value);
    if (validateTTSVoice(value) === null) {
      updateTTSVoice(value);
    }
  };

  const onBargeInChange = (checked: boolean): void => {
    setBargeIn(checked);
    updateBargeIn(checked);
  };

  const onNoiseSuppressionChange = (checked: boolean): void => {
    setNoiseSuppression(checked);
    updateNoiseSuppression(checked);
  };

  const onNoiseSuppressionDbChange = (values: number[]): void => {
    const db = values[0] ?? 0;
    setNoiseSuppressionDb(db);
    updateNoiseSuppressionDb(db);
  };

  const onTtsPhraseLimitRunesChange = (values: number[]): void => {
    const runes = values[0] ?? DEFAULT_TTS_PHRASE_LIMIT_RUNES;
    setTtsPhraseLimitRunes(runes);
    updateTTSPhraseLimitRunes(runes);
  };

  const onPreserveThinkingChange = (checked: boolean): void => {
    setPreserveThinking(checked);
    updatePreserveThinking(checked);
  };

  const onPlaybackVolumeChange = (values: number[]): void => {
    const percent = values[0] ?? 0;
    const volume = percent / 100;
    setPlaybackVolume(volume);
    // Live playback volume applies immediately; persistence goes through the
    // shared 300 ms debounced settings save.
    void useVoiceStore.getState().setVolume(volume);
    updatePlaybackVolume(volume);
  };

  const onAudioInputDeviceChange = (id: string): void => {
    setAudioInputDevice(id);
    updateAudioInputDevice(id);
  };

  const onAudioOutputDeviceChange = (id: string): void => {
    setAudioOutputDevice(id);
    updateAudioOutputDevice(id);
  };

  if (loading && !settings) {
    return (
      <div className="flex h-full items-center justify-center gap-2 text-sm text-muted-foreground">
        <Loader2 className="size-4 animate-spin" aria-hidden />
        Loading settings…
      </div>
    );
  }

  if (!settings) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-3 p-8 text-center">
        <p className="text-sm text-destructive">{error ?? "Could not load settings."}</p>
        <Button variant="outline" size="sm" onClick={() => void load()}>
          Retry
        </Button>
      </div>
    );
  }

  const isSaving = saving || pending;
  const voiceInvalid =
    ttsVoiceError !== null ||
    arbiterPromptError !== null ||
    arbiterRetortPromptError !== null;
  const modelInvalid = !isValid;
  const hasValidationErrors = modelInvalid || voiceInvalid;

  return (
    <div className="flex h-full flex-col">
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto flex w-full max-w-4xl flex-col gap-6 p-6">
          <header>
            <h1 className="text-xl font-semibold tracking-tight">Settings</h1>
            <p className="mt-1 text-sm text-muted-foreground">
              Changes are saved automatically and apply to the next message or voice turn.
            </p>
          </header>

          <Tabs
            value={tab}
            onValueChange={(value) => setTab(value as SettingsTab)}
            className="gap-6"
          >
            <TabsList>
              <TabsTrigger value="model">
                Model
                {modelInvalid && <TabErrorDot />}
              </TabsTrigger>
              <TabsTrigger value="audio">Audio</TabsTrigger>
              <TabsTrigger value="voice">
                Voice
                {voiceInvalid && <TabErrorDot />}
              </TabsTrigger>
              <TabsTrigger value="profiles">Engine profiles</TabsTrigger>
            </TabsList>

            <TabsContent value="model" className="flex flex-col gap-6">
              <Card>
                <CardHeader>
                  <CardTitle>Default model</CardTitle>
                  <CardDescription>
                    LLM profile, system prompt and default generation parameters.
                  </CardDescription>
                </CardHeader>

                <CardContent className="flex flex-col gap-5">
                  <div className="flex flex-col gap-2">
                    <Label htmlFor="llm-profile">LLM profile</Label>
                    <Select value={llmProfileId} onValueChange={onLlmProfileChange}>
                      <SelectTrigger id="llm-profile" className="w-full">
                        <SelectValue placeholder="Select a profile" />
                      </SelectTrigger>
                      <SelectContent>
                        {llmProfiles.map((profile) => (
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
                    {llmProfiles.length === 0 && (
                      <ProfilesEmptyHint
                        loading={profilesLoading}
                        onOpenProfiles={openProfilesTab}
                      />
                    )}
                  </div>

                  <div className="flex flex-col gap-3 rounded-lg border bg-muted/30 p-3 sm:flex-row sm:items-center sm:justify-between">
                    <div className="flex flex-col gap-1">
                      <Label>Context window</Label>
                      <p className="text-xs text-muted-foreground">
                        Set on the LLM profile (context_window); conversation history is
                        trimmed to fit.
                      </p>
                    </div>
                    <div className="flex shrink-0 flex-col items-start gap-1.5 sm:items-end">
                      <span className="text-sm font-medium tabular-nums">
                        {contextWindow > 0
                          ? `${contextWindow} tokens`
                          : "Not set — conversation history is not trimmed"}
                      </span>
                      <Button
                        type="button"
                        variant="link"
                        size="xs"
                        className="h-auto p-0"
                        onClick={openProfilesTab}
                      >
                        Open Engine profiles
                      </Button>
                    </div>
                  </div>

                  <div className="flex items-start justify-between gap-4 rounded-lg border bg-muted/30 p-3">
                    <div className="flex flex-col gap-1">
                      <Label htmlFor="preserve-thinking">Preserve reasoning</Label>
                      <p id="preserve-thinking-hint" className="text-xs text-muted-foreground">
                        Send saved reasoning back to the model in the conversation history.
                        Applies from the next reply.
                      </p>
                    </div>
                    <Switch
                      id="preserve-thinking"
                      checked={preserveThinking}
                      onCheckedChange={onPreserveThinkingChange}
                      aria-describedby="preserve-thinking-hint"
                      className="mt-0.5"
                    />
                  </div>

                  <div className="flex flex-col gap-2">
                    <Label htmlFor="system-prompt">System prompt</Label>
                    <Textarea
                      id="system-prompt"
                      value={systemPrompt}
                      onChange={(event) => onSystemPromptChange(event.target.value)}
                      placeholder="Define how Lily should behave…"
                      rows={4}
                    />
                  </div>

                  <fieldset className="flex flex-col gap-3">
                    <legend className="mb-1 text-sm font-medium">Generation parameters</legend>
                    <p className="-mt-1 text-xs text-muted-foreground">
                      Leave a field empty to keep the parameter unset (null) and use the backend
                      default; 0 is an explicit value.
                    </p>
                    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                      {PARAM_FIELDS.map((field) => {
                        const fieldError = validationErrors[field.key];
                        const inputId = `params-${field.key}`;
                        return (
                          <div key={field.key} className="flex flex-col gap-1.5">
                            <Label htmlFor={inputId}>{field.label}</Label>
                            <Input
                              id={inputId}
                              type="number"
                              inputMode="decimal"
                              value={params[field.key]}
                              min={field.min}
                              max={field.max}
                              step={field.integer ? 1 : "any"}
                              onChange={(event) =>
                                onParamsChange({ ...params, [field.key]: event.target.value })
                              }
                              aria-invalid={fieldError ? true : undefined}
                              aria-describedby={
                                fieldError ? `${inputId}-error` : `${inputId}-hint`
                              }
                              placeholder="—"
                            />
                            {fieldError ? (
                              <p id={`${inputId}-error`} className="text-xs text-destructive">
                                {fieldError}
                              </p>
                            ) : (
                              <p
                                id={`${inputId}-hint`}
                                className="text-xs text-muted-foreground"
                              >
                                {field.hint}
                              </p>
                            )}
                          </div>
                        );
                      })}

                      <div className="flex flex-col gap-1.5 sm:col-span-2">
                        <Label htmlFor="params-stop">Stop sequences</Label>
                        <Input
                          id="params-stop"
                          value={params.stop}
                          onChange={(event) =>
                            onParamsChange({ ...params, stop: event.target.value })
                          }
                          aria-invalid={validationErrors.stop ? true : undefined}
                          aria-describedby={
                            validationErrors.stop ? "params-stop-error" : "params-stop-hint"
                          }
                          placeholder="For example: STOP, END"
                        />
                        {validationErrors.stop ? (
                          <p id="params-stop-error" className="text-xs text-destructive">
                            {validationErrors.stop}
                          </p>
                        ) : (
                          <p id="params-stop-hint" className="text-xs text-muted-foreground">
                            Stops generation on substrings, comma-separated (up to{" "}
                            {MAX_STOP_SEQUENCES}).
                          </p>
                        )}
                      </div>
                    </div>
                  </fieldset>
                </CardContent>
              </Card>
            </TabsContent>

            <TabsContent value="audio">
              <AudioSettingsSection
                audioInputDevice={audioInputDevice}
                audioOutputDevice={audioOutputDevice}
                onAudioInputDeviceChange={onAudioInputDeviceChange}
                onAudioOutputDeviceChange={onAudioOutputDeviceChange}
                playbackVolume={playbackVolume}
                onPlaybackVolumeChange={onPlaybackVolumeChange}
              />
            </TabsContent>

            <TabsContent value="voice" className="flex flex-col gap-6">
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
                        value={sttProfile || NONE_VALUE}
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
                          onOpenProfiles={openProfilesTab}
                        />
                      )}
                    </div>

                    <div className="flex flex-col gap-2">
                      <Label htmlFor="tts-profile">TTS profile</Label>
                      <Select
                        value={ttsProfile || NONE_VALUE}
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
                          onOpenProfiles={openProfilesTab}
                        />
                      )}
                    </div>
                  </div>

                  <div className="flex flex-col gap-1.5">
                    <Label htmlFor="tts-voice">TTS voice</Label>
                    <Input
                      id="tts-voice"
                      value={ttsVoice}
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
                        {ttsPhraseLimitRunes} characters
                      </span>
                    </div>
                    <Slider
                      id="tts-phrase-limit"
                      aria-labelledby="tts-phrase-limit-label"
                      aria-describedby="tts-phrase-limit-hint"
                      min={MIN_TTS_PHRASE_LIMIT_RUNES}
                      max={MAX_TTS_PHRASE_LIMIT_RUNES}
                      step={TTS_PHRASE_LIMIT_STEP_RUNES}
                      value={[ttsPhraseLimitRunes]}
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
                      checked={bargeIn}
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
                      checked={noiseSuppression}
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
                        {noiseSuppressionDb} dB
                      </span>
                    </div>
                    <Slider
                      id="noise-suppression-db"
                      aria-labelledby="noise-suppression-db-label"
                      min={0}
                      max={40}
                      step={1}
                      value={[noiseSuppressionDb]}
                      onValueChange={onNoiseSuppressionDbChange}
                      disabled={!noiseSuppression}
                    />
                    <p className="text-xs text-muted-foreground">
                      Maximum attenuation 0–40 dB; higher values suppress more but may make
                      interrupting harder.
                    </p>
                  </div>

                  <div className="flex flex-col gap-2">
                    <Label htmlFor="arbiter-profile">Decision model (interruption arbiter)</Label>
                    <Select
                      value={arbiterProfileId || NONE_VALUE}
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
                        onOpenProfiles={openProfilesTab}
                      />
                    )}
                    <p className="text-xs text-muted-foreground">
                      Optional decision model that picks yield, continue or retort when you speak
                      during playback; retort replies are written by the main LLM with the retort
                      prompt under &ldquo;Decision and retort prompts (advanced)&rdquo;. Empty =
                      Lily yields immediately. Used when voice barge-in is on.
                    </p>
                  </div>

                  <Collapsible open={promptsOpen} onOpenChange={setPromptsOpen}>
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
                          {settings.arbiterDefaultPrompt ||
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
                            disabled={arbiterSystemPrompt === ""}
                          >
                            Reset to default
                          </Button>
                        </div>
                        <Textarea
                          id="arbiter-system-prompt"
                          value={arbiterSystemPrompt}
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
                          {settings.arbiterRetortDefaultPrompt ||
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
                            disabled={arbiterRetortPrompt === ""}
                          >
                            Reset to default
                          </Button>
                        </div>
                        <Textarea
                          id="arbiter-retort-prompt"
                          value={arbiterRetortPrompt}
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
            </TabsContent>

            <TabsContent
              value="profiles"
              forceMount
              hidden={tab !== "profiles"}
              className="flex flex-col gap-6 data-[state=inactive]:hidden"
            >
              <EngineProfilesCard />
            </TabsContent>
          </Tabs>
        </div>
      </div>

      <div className="border-t bg-background">
        <div
          className="mx-auto flex w-full max-w-4xl items-center justify-between gap-3 px-6 py-3 text-sm"
          role="status"
          aria-live="polite"
        >
          <div className="flex min-w-0 items-center gap-2">
            {isSaving ? (
              <span className="flex items-center gap-2 text-muted-foreground">
                <Loader2 className="size-4 animate-spin" aria-hidden />
                Saving…
              </span>
            ) : error ? (
              <button
                type="button"
                onClick={dismissError}
                className="truncate text-left text-destructive hover:underline"
                title={error}
              >
                {error}
              </button>
            ) : hasValidationErrors ? (
              <span className="text-muted-foreground">Fix invalid fields to save</span>
            ) : lastSavedAt !== null ? (
              <span className="flex items-center gap-1.5 text-muted-foreground">
                <Check className="size-4 text-primary" aria-hidden />
                Saved
              </span>
            ) : null}
          </div>

          {error && !isSaving && (
            <Button variant="outline" size="sm" onClick={retrySave}>
              Retry
            </Button>
          )}
        </div>
      </div>
    </div>
  );
}
