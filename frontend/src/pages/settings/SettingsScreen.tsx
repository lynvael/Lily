import { useCallback, useEffect, useState, type ReactNode } from "react";
import { Check, Loader2 } from "lucide-react";
import { ErrorNotice } from "../../shared/ui/ErrorNotice";
import { Button } from "../../shared/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "../../shared/ui/tabs";
import {
  deriveSaveStatus,
  isRetryAvailable,
  saveFailureFallback,
  saveFailureOperation,
  useSettingsStore,
} from "../../entities/settings";
import { useMCPStore } from "../../entities/mcp";
import { useProfilesStore } from "../../entities/profile";
import { AdvancedSettingsSection } from "./sections/AdvancedSettingsSection";
import { AudioSettingsSection } from "./sections/AudioSettingsSection";
import { EngineProfilesCard } from "./profiles/EngineProfilesCard";
import { InstructionsSettingsSection } from "./sections/InstructionsSettingsSection";
import { IntegrationsSettingsSection } from "./sections/IntegrationsSettingsSection";
import { MCPSettingsSection } from "./sections/MCPSettingsSection";
import { ModelSettingsSection } from "./sections/ModelSettingsSection";
import { ToolsSettingsSection } from "./sections/ToolsSettingsSection";
import type { ParamsDraft } from "./sampling";
import { validateDictationDelays } from "./settingsDraft";
import { VoiceSettingsSection } from "./sections/VoiceSettingsSection";
import { useDefaultModelController } from "./useDefaultModelController";
import { useSettingsDraft } from "./useSettingsDraft";

type SettingsTab =
  | "model"
  | "audio"
  | "voice"
  | "advanced"
  | "tools"
  | "mcp"
  | "integrations"
  | "instructions"
  | "profiles";

function TabErrorDot() {
  return (
    <>
      <span className="size-1.5 rounded-full bg-destructive" aria-hidden />
      <span className="sr-only">(has validation errors)</span>
    </>
  );
}

export function SettingsScreen({ bottomPanel }: { bottomPanel?: ReactNode }) {
  const settings = useSettingsStore((state) => state.settings);
  const loading = useSettingsStore((state) => state.loading);
  const saving = useSettingsStore((state) => state.saving);
  const pending = useSettingsStore((state) => state.pending);
  const error = useSettingsStore((state) => state.error);
  const lastSavedAt = useSettingsStore((state) => state.lastSavedAt);
  const writeFailed = useSettingsStore((state) => state.writeFailed);
  const refreshFailed = useSettingsStore((state) => state.refreshFailed);
  const load = useSettingsStore((state) => state.load);
  const updatePlaybackVolume = useSettingsStore((state) => state.updatePlaybackVolume);
  const updateAudioInputDevice = useSettingsStore((state) => state.updateAudioInputDevice);
  const updateAudioOutputDevice = useSettingsStore((state) => state.updateAudioOutputDevice);
  const updateMicSensitivityDb = useSettingsStore(
    (state) => state.updateMicSensitivityDb,
  );
  const persistDictationDelays = useSettingsStore(
    (state) => state.persistDictationDelays,
  );
  const retrySave = useSettingsStore((state) => state.retrySave);
  const flushPending = useSettingsStore((state) => state.flushPending);
  const dismissError = useSettingsStore((state) => state.dismissError);

  const profilesSnapshot = useProfilesStore((state) => state.snapshot);
  const profilesLoading = useProfilesStore((state) => state.loading);
  const pendingLlmProfileId = useSettingsStore((state) =>
    state.profileSwitch.pending ? state.profileSwitch.target : null,
  );

  const [tab, setTab] = useState<SettingsTab>("model");
  const [promptsOpen, setPromptsOpen] = useState(false);
  const [advancedFocus, setAdvancedFocus] = useState<keyof ParamsDraft | null>(null);

  const {
    draft,
    updateField,
    effectiveLlmProfileId,
    contextWindow,
    validationErrors,
    maxTokensContextError,
    fragmentSilenceError,
    sendSilenceError,
    advancedInvalid,
    audioInvalid,
    voiceInvalid,
    ttsVoiceError,
    arbiterPromptError,
    arbiterRetortPromptError,
    hasValidationErrors,
  } = useSettingsDraft(settings, profilesSnapshot, pendingLlmProfileId);

  const defaultModel = useDefaultModelController(
    draft,
    updateField,
    profilesSnapshot,
    effectiveLlmProfileId,
  );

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

  const clearAdvancedFocus = useCallback(() => setAdvancedFocus(null), []);

  const refreshMCPAfterToolsChange = useCallback(() => {
    void useMCPStore.getState().refreshAfterToolsChange().catch(() => undefined);
  }, []);

  const openProfilesTab = (): void => setTab("profiles");

  const openAdvancedParam = (field: keyof ParamsDraft): void => {
    setTab("advanced");
    setAdvancedFocus(field);
  };

  const onPlaybackVolumeChange = (values: number[]): void => {
    const percent = values[0] ?? 0;
    const volume = percent / 100;
    updateField("playbackVolume", volume);
    // Persistence goes through the shared 300 ms debounced settings save;
    // live playback volume is applied by the Audio card.
    updatePlaybackVolume(volume);
  };

  const onMicSensitivityDbChange = (values: number[]): void => {
    const db = values[0] ?? draft.micSensitivityDb;
    updateField("micSensitivityDb", db);
    updateMicSensitivityDb(db);
  };

  const onAudioInputDeviceChange = (id: string): void => {
    updateField("audioInputDevice", id);
    updateAudioInputDevice(id);
  };

  const onAudioOutputDeviceChange = (id: string): void => {
    updateField("audioOutputDevice", id);
    updateAudioOutputDevice(id);
  };

  const onFragmentSilenceMsChange = (value: number): void => {
    updateField("fragmentSilenceMs", value);
    const errors = validateDictationDelays(value, draft.sendSilenceMs);
    if (errors.fragmentSilenceError === null && errors.sendSilenceError === null) {
      void persistDictationDelays(value, draft.sendSilenceMs);
    }
  };

  const onSendSilenceMsChange = (value: number): void => {
    updateField("sendSilenceMs", value);
    const errors = validateDictationDelays(draft.fragmentSilenceMs, value);
    if (errors.fragmentSilenceError === null && errors.sendSilenceError === null) {
      void persistDictationDelays(draft.fragmentSilenceMs, value);
    }
  };

  if (!settings) {
    return (
      <div className="flex h-full flex-col">
        <div
          id="settings-content"
          tabIndex={-1}
          className="min-h-0 flex-1 overflow-y-auto outline-none"
        >
          {loading || error === null ? (
            <div className="flex h-full items-center justify-center gap-2 text-sm text-muted-foreground">
              <Loader2 className="size-4 animate-spin" aria-hidden />
              Loading settings…
            </div>
          ) : (
            <div className="flex h-full flex-col items-center justify-center p-8">
              <ErrorNotice
                operation="settings.load"
                diagnostic={error}
                onRetry={() => void load()}
                className="w-full max-w-md"
              />
            </div>
          )}
        </div>
        {bottomPanel}
      </div>
    );
  }

  const saveStatus = deriveSaveStatus({
    saving,
    pending,
    writeFailed,
    refreshFailed,
    lastSavedAt,
  });
  const isSaving = saveStatus === "saving" || saveStatus === "pending";
  const retryAvailable = isRetryAvailable(saveStatus);
  const footerFailure = saveFailureOperation(saveStatus);

  return (
    <div className="flex h-full flex-col">
      <div id="settings-content" tabIndex={-1} className="min-h-0 flex-1 overflow-y-auto outline-none">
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
            <TabsList className="h-auto max-w-full flex-wrap justify-start">
              <TabsTrigger value="model" className="flex-none">
                Model
              </TabsTrigger>
              <TabsTrigger value="audio" className="flex-none">
                Audio
                {audioInvalid && <TabErrorDot />}
              </TabsTrigger>
              <TabsTrigger value="voice" className="flex-none">
                Voice
                {voiceInvalid && <TabErrorDot />}
              </TabsTrigger>
              <TabsTrigger value="advanced" className="flex-none">
                Advanced
                {advancedInvalid && <TabErrorDot />}
              </TabsTrigger>
              <TabsTrigger value="tools" className="flex-none">
                Tools
              </TabsTrigger>
              <TabsTrigger value="mcp" className="flex-none">
                MCP
              </TabsTrigger>
              <TabsTrigger value="integrations" className="flex-none">
                Integrations
              </TabsTrigger>
              <TabsTrigger value="instructions" className="flex-none">
                Instructions
              </TabsTrigger>
              <TabsTrigger value="profiles" className="flex-none">
                Engine profiles
              </TabsTrigger>
            </TabsList>

            <TabsContent value="model" className="flex flex-col gap-6">
              <ModelSettingsSection
                draft={draft}
                updateField={updateField}
                onLlmProfileChange={defaultModel.changeLlmProfileId}
                onSystemPromptChange={defaultModel.changeSystemPrompt}
                contextWindow={contextWindow}
                maxTokensContextError={maxTokensContextError}
                onReviewMaxTokens={() => openAdvancedParam("maxTokens")}
                profilesSnapshot={profilesSnapshot}
                profilesLoading={profilesLoading}
                effectiveLlmProfileId={effectiveLlmProfileId}
                onOpenProfiles={openProfilesTab}
              />
            </TabsContent>

            <TabsContent value="audio">
              <AudioSettingsSection
                audioInputDevice={draft.audioInputDevice}
                audioOutputDevice={draft.audioOutputDevice}
                onAudioInputDeviceChange={onAudioInputDeviceChange}
                onAudioOutputDeviceChange={onAudioOutputDeviceChange}
                micSensitivityDb={draft.micSensitivityDb}
                onMicSensitivityDbChange={onMicSensitivityDbChange}
                fragmentSilenceMs={draft.fragmentSilenceMs}
                sendSilenceMs={draft.sendSilenceMs}
                fragmentSilenceError={fragmentSilenceError}
                sendSilenceError={sendSilenceError}
                onFragmentSilenceMsChange={onFragmentSilenceMsChange}
                onSendSilenceMsChange={onSendSilenceMsChange}
                playbackVolume={draft.playbackVolume}
                onPlaybackVolumeChange={onPlaybackVolumeChange}
              />
            </TabsContent>

            <TabsContent value="voice" className="flex flex-col gap-6">
              <VoiceSettingsSection
                draft={draft}
                updateField={updateField}
                ttsVoiceError={ttsVoiceError}
                profilesSnapshot={profilesSnapshot}
                profilesLoading={profilesLoading}
                onOpenProfiles={openProfilesTab}
              />
            </TabsContent>

            <TabsContent value="advanced" className="flex flex-col gap-6">
              <AdvancedSettingsSection
                draft={draft}
                updateField={updateField}
                validationErrors={validationErrors}
                onParamFieldChange={defaultModel.changeParamField}
                focusField={advancedFocus}
                onFocusHandled={clearAdvancedFocus}
                profilesSnapshot={profilesSnapshot}
                profilesLoading={profilesLoading}
                onOpenProfiles={openProfilesTab}
                promptsOpen={promptsOpen}
                onPromptsOpenChange={setPromptsOpen}
                arbiterDefaultPrompt={settings.arbiterDefaultPrompt}
                arbiterRetortDefaultPrompt={settings.arbiterRetortDefaultPrompt}
                arbiterPromptError={arbiterPromptError}
                arbiterRetortPromptError={arbiterRetortPromptError}
              />
            </TabsContent>

            <TabsContent value="tools" className="flex flex-col gap-6">
              <ToolsSettingsSection onToolsSaved={refreshMCPAfterToolsChange} />
            </TabsContent>

            <TabsContent value="mcp" className="flex flex-col gap-6">
              <MCPSettingsSection />
            </TabsContent>

            <TabsContent value="integrations" className="flex flex-col gap-6">
              <IntegrationsSettingsSection />
            </TabsContent>

            <TabsContent
              value="instructions"
              forceMount
              hidden={tab !== "instructions"}
              className="flex flex-col gap-6 data-[state=inactive]:hidden"
            >
              <InstructionsSettingsSection />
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

      {bottomPanel}

      <div className="border-t bg-background">
        <div
          className="mx-auto flex w-full max-w-4xl items-center justify-between gap-3 px-6 py-3 text-sm"
          role="status"
          aria-live="polite"
        >
          {footerFailure && error ? (
            <ErrorNotice
              role="none"
              operation={footerFailure}
              diagnostic={error}
              onRetry={retrySave}
              onDismiss={dismissError}
              className="w-full"
            />
          ) : (
            <>
              <div className="flex min-w-0 items-center gap-2">
                {isSaving ? (
                  <span className="flex items-center gap-2 text-muted-foreground">
                    <Loader2 className="size-4 animate-spin" aria-hidden />
                    Saving…
                  </span>
                ) : footerFailure ? (
                  <span className="truncate text-destructive">
                    {saveFailureFallback(footerFailure)}
                  </span>
                ) : hasValidationErrors ? (
                  <span className="text-muted-foreground">Fix invalid fields to save</span>
                ) : saveStatus === "saved" ? (
                  <span className="flex items-center gap-1.5 text-muted-foreground">
                    <Check className="size-4 text-primary" aria-hidden />
                    Saved
                  </span>
                ) : null}
              </div>

              {retryAvailable && (
                <Button variant="outline" size="sm" onClick={retrySave}>
                  Retry
                </Button>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  );
}
