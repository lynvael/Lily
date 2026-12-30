import { create } from "zustand";
import type {
  Backend,
  Settings,
  UpdateDefaultModelArgs,
} from "../../shared/api/backend";
import {
  DEFAULT_FRAGMENT_SILENCE_MS,
  DEFAULT_LILY_VOICE_ENABLED,
  DEFAULT_MIC_SENSITIVITY_DB,
  DEFAULT_MICROPHONE_ENABLED,
  DEFAULT_PRESERVE_THINKING,
  DEFAULT_SEND_SILENCE_MS,
} from "../../shared/api/defaults.ts";
import { errorMessage } from "../../shared/lib/utils.ts";
import {
  applySuccessfulDefaultModel,
  cancelProfileSwitch,
  cleanupFailedProfileSwitch,
  cleanupPendingProfileSwitch,
  clearProfileSwitchFailure,
  cloneDefaultModelArgs,
  IDLE_PROFILE_SWITCH,
  resolveEffectiveDefaultModelArgs,
  settleProfileSwitch,
  startProfileSwitch,
  withProfileId,
  type ProfileSwitchResult,
  type ProfileSwitchState,
} from "./profileSwitch.ts";
import {
  applySuccessfulCapabilities,
  hasUpdates,
  mergeUpdates,
  planAfterFlush,
  runSettingsOperations,
  type PendingUpdates,
  type SettingsOperations,
} from "./settingsSave.ts";

/** All settings edits are debounced 300 ms after the last change (no Save button). */
export const SETTINGS_SAVE_DEBOUNCE_MS = 300;

function normalizeSettings(settings: Settings): Settings {
  return {
    ...settings,
    micSensitivityDb:
      typeof settings.micSensitivityDb === "number" &&
      Number.isFinite(settings.micSensitivityDb)
        ? settings.micSensitivityDb
        : DEFAULT_MIC_SENSITIVITY_DB,
    fragmentSilenceMs:
      typeof settings.fragmentSilenceMs === "number" &&
      Number.isFinite(settings.fragmentSilenceMs)
        ? settings.fragmentSilenceMs
        : DEFAULT_FRAGMENT_SILENCE_MS,
    sendSilenceMs:
      typeof settings.sendSilenceMs === "number" && Number.isFinite(settings.sendSilenceMs)
        ? settings.sendSilenceMs
        : DEFAULT_SEND_SILENCE_MS,
    preserveThinking:
      typeof settings.preserveThinking === "boolean"
        ? settings.preserveThinking
        : DEFAULT_PRESERVE_THINKING,
    microphoneEnabled:
      typeof settings.microphoneEnabled === "boolean"
        ? settings.microphoneEnabled
        : DEFAULT_MICROPHONE_ENABLED,
    lilyVoiceEnabled:
      typeof settings.lilyVoiceEnabled === "boolean"
        ? settings.lilyVoiceEnabled
        : DEFAULT_LILY_VOICE_ENABLED,
  };
}

interface SelectorWaiter {
  requestId: number;
  profileId: string;
  resolve: (result: ProfileSwitchResult) => void;
}

export interface SettingsState {
  settings: Settings | null;
  loading: boolean;
  /** A bound save call is in flight. */
  saving: boolean;
  /** An edit is waiting for the debounce timer or queued behind a save. */
  pending: boolean;
  error: string | null;
  /** Timestamp of the last successful save (for the "Saved" status). */
  lastSavedAt: number | null;
  /** Fields whose write failed and wait for retry; survives error dismissal. */
  writeFailed: boolean;
  /** Writes succeeded but re-reading settings failed; retry refreshes only. */
  refreshFailed: boolean;
  /** Optimistic composer LLM-profile switch state, separate from committed settings. */
  profileSwitch: ProfileSwitchState;

  load: () => Promise<void>;
  updateDefaultModel: (args: UpdateDefaultModelArgs) => void;
  selectLlmProfile: (profileId: string) => Promise<ProfileSwitchResult>;
  dismissProfileSwitchError: () => void;
  effectiveDefaultModelArgs: () => UpdateDefaultModelArgs | null;
  selectSTTProfile: (id: string) => void;
  selectTTSProfile: (id: string) => void;
  selectArbiterProfile: (id: string) => void;
  updateArbiterSystemPrompt: (prompt: string) => void;
  updateArbiterRetortPrompt: (prompt: string) => void;
  updateTTSVoice: (voice: string) => void;
  updateBargeIn: (enabled: boolean) => void;
  updateNoiseSuppression: (enabled: boolean) => void;
  updateNoiseSuppressionDb: (db: number) => void;
  updateMicSensitivityDb: (db: number) => void;
  updateFragmentSilenceMs: (ms: number) => void;
  updateSendSilenceMs: (ms: number) => void;
  /** Persists a validated dictation pause pair in a backend-valid order. */
  persistDictationDelays: (fragmentMs: number, sendMs: number) => Promise<void>;
  updateTTSPhraseLimitRunes: (runes: number) => void;
  updatePreserveThinking: (enabled: boolean) => void;
  updateMicrophoneEnabled: (enabled: boolean) => void;
  updateLilyVoiceEnabled: (enabled: boolean) => void;
  updatePlaybackVolume: (volume: number) => void;
  updateAudioInputDevice: (id: string) => void;
  updateAudioOutputDevice: (id: string) => void;
  retrySave: () => void;
  flushPending: () => Promise<void>;
  dismissError: () => void;
}

export function createSettingsStore(backend: () => Backend) {
  return create<SettingsState>()((set, get) => {
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  let pending: PendingUpdates = {};
  let failed: PendingUpdates | null = null;
  let refreshFailed = false;
  let lastEditAt = 0;
  let flushing = false;
  let flushPromise: Promise<void> | null = null;
  let flushImmediately = false;
  let inFlightBatch: PendingUpdates | null = null;
  let unrefreshedDefaultModel: UpdateDefaultModelArgs | null = null;
  let profileSwitchRequestSeq = 0;
  let pendingSelectorWaiter: SelectorWaiter | null = null;
  let inFlightSelectorWaiter: SelectorWaiter | null = null;

  const clearTimer = (): void => {
    if (debounceTimer !== null) {
      clearTimeout(debounceTimer);
      debounceTimer = null;
    }
  };

  const getPendingSelectorProfile = (): string | null =>
    pendingSelectorWaiter?.profileId ?? null;

  const currentEffectiveDefaultModel = (): UpdateDefaultModelArgs | null =>
    resolveEffectiveDefaultModelArgs({
      pending: pending.defaultModel,
      inFlight: inFlightBatch?.defaultModel,
      failed: failed?.defaultModel ?? undefined,
      unrefreshed: unrefreshedDefaultModel ?? undefined,
      committed: get().settings?.defaultModel ?? null,
    });

  function schedule(delayMs: number): void {
    clearTimer();
    debounceTimer = setTimeout(() => {
      debounceTimer = null;
      void flush();
    }, delayMs);
  }

  function queue(patch: PendingUpdates, immediate = false): void {
    // Failed fields are retried together with the next edit (latest value wins).
    pending = mergeUpdates(failed, pending, patch);
    failed = null;
    refreshFailed = false;
    lastEditAt = Date.now();
    set({ pending: true, error: null, writeFailed: false, refreshFailed: false });
    if (immediate) {
      flushImmediately = true;
      void flush();
    } else {
      schedule(SETTINGS_SAVE_DEBOUNCE_MS);
    }
  }

  // Serialized flush: only one batch runs at a time, so the last edit wins and
  // GetSettings re-reads never race with an older response.
  function startFlush(): Promise<void> {
    if (flushPromise) {
      return flushPromise;
    }
    const promise = flushBatch().finally(() => {
      if (flushPromise === promise) {
        flushPromise = null;
      }
      if (!hasUpdates(pending)) {
        return;
      }
      if (flushImmediately) {
        flushImmediately = false;
        void startFlush();
      } else {
        const remaining = Math.max(0, SETTINGS_SAVE_DEBOUNCE_MS - (Date.now() - lastEditAt));
        schedule(remaining);
      }
    });
    flushPromise = promise;
    return promise;
  }

  function flush(): Promise<void> {
    return startFlush();
  }

  async function flushBatch(): Promise<void> {
    clearTimer();
    if (flushing) {
      return;
    }
    flushImmediately = false;
    const hasBatch = hasUpdates(pending);
    if (!hasBatch && !refreshFailed) {
      set({ pending: false });
      return;
    }

    const batch = pending;
    pending = {};
    const refreshOnly = !hasBatch;
    refreshFailed = false;
    flushing = true;
    inFlightBatch = batch;

    if (pendingSelectorWaiter !== null) {
      const waiter = pendingSelectorWaiter;
      pendingSelectorWaiter = null;
      if (batch.defaultModel?.llmProfileId === waiter.profileId) {
        inFlightSelectorWaiter = waiter;
      } else {
        waiter.resolve({
          requestId: waiter.requestId,
          profileId: waiter.profileId,
          outcome: "superseded",
        });
        const previousSwitch = get().profileSwitch;
        set({
          profileSwitch: cancelProfileSwitch(
            previousSwitch,
            waiter.requestId,
            profileSwitchRequestSeq,
          ),
        });
      }
    }

    set({
      saving: true,
      pending: hasBatch,
      error: null,
      writeFailed: false,
      refreshFailed: false,
    });

    let failedWrites: PendingUpdates = {};
    let writeError: unknown;
    let refreshError: unknown;
    let refreshDidFail = false;
    let rawWriteFailed = false;
    let defaultModelWriteFailed = false;
    let selectorDiagnostic: string | undefined;
    let selectorFailureTarget: string | null = null;
    const selectorBatch = inFlightSelectorWaiter !== null;

    const finalizeFailedWrites = (): void => {
      rawWriteFailed = hasUpdates(failedWrites);
      if (
        batch.defaultModel === undefined ||
        failedWrites.defaultModel === undefined
      ) {
        return;
      }
      defaultModelWriteFailed = true;
      if (inFlightSelectorWaiter === null) {
        return;
      }
      selectorDiagnostic = errorMessage(writeError);
      const cleaned = cleanupFailedProfileSwitch({
        failedModel: failedWrites.defaultModel,
        committed: get().settings?.defaultModel ?? null,
        selectorTarget: inFlightSelectorWaiter.profileId,
      });
      if (!cleaned.selectorFailed) {
        return;
      }
      selectorFailureTarget = inFlightSelectorWaiter.profileId;
      if (cleaned.failedModel === null) {
        const { defaultModel: _dropped, ...rest } = failedWrites;
        failedWrites = rest;
      } else {
        failedWrites = { ...failedWrites, defaultModel: cleaned.failedModel };
      }
    };

    try {
      const api = backend();
      const operations: SettingsOperations = {
        defaultModel: (args) => api.updateDefaultModel(args),
        sttProfile: (id) => api.selectSTTProfile(id),
        ttsProfile: (id) => api.selectTTSProfile(id),
        arbiterProfileId: (id) => api.selectArbiterProfile(id),
        arbiterSystemPrompt: (prompt) => api.updateArbiterSystemPrompt(prompt),
        arbiterRetortPrompt: (prompt) => api.updateArbiterRetortPrompt(prompt),
        ttsVoice: (voice) => api.updateTTSVoice(voice),
        bargeIn: (enabled) => api.updateBargeIn(enabled),
        noiseSuppression: (enabled) => api.updateNoiseSuppression(enabled),
        noiseSuppressionDb: (db) => api.updateNoiseSuppressionDb(db),
        micSensitivityDb: (db) => api.updateMicSensitivityDb(db),
        fragmentSilenceMs: (ms) => api.updateFragmentSilenceMs(ms),
        sendSilenceMs: (ms) => api.updateSendSilenceMs(ms),
        ttsPhraseLimitRunes: (runes) => api.updateTTSPhraseLimitRunes(runes),
        preserveThinking: (enabled) => api.updatePreserveThinking(enabled),
        microphoneEnabled: (enabled) => api.updateMicrophoneEnabled(enabled),
        lilyVoiceEnabled: (enabled) => api.updateLilyVoiceEnabled(enabled),
        playbackVolume: (volume) => api.updatePlaybackVolume(volume),
        audioInputDevice: (id) => api.selectAudioInputDevice(id),
        audioOutputDevice: (id) => api.selectAudioOutputDevice(id),
      };

      const committed = get().settings;
      const outcome = await runSettingsOperations(
        batch,
        operations,
        committed
          ? {
              fragmentSilenceMs: committed.fragmentSilenceMs,
              sendSilenceMs: committed.sendSilenceMs,
            }
          : undefined,
      );
      failedWrites = outcome.failed;
      writeError = outcome.firstError;
      finalizeFailedWrites();

      const currentSettings = get().settings;
      if (currentSettings) {
        let patched = applySuccessfulCapabilities(currentSettings, batch, failedWrites);
        if (!defaultModelWriteFailed) {
          if (batch.defaultModel !== undefined) {
            unrefreshedDefaultModel = cloneDefaultModelArgs(batch.defaultModel);
          }
          patched = applySuccessfulDefaultModel(
            patched,
            batch.defaultModel,
            failedWrites.defaultModel,
          );
        }
        if (patched !== currentSettings) {
          set({ settings: patched });
        }
      } else if (!defaultModelWriteFailed && batch.defaultModel !== undefined) {
        unrefreshedDefaultModel = cloneDefaultModelArgs(batch.defaultModel);
      }

      if (outcome.succeeded || refreshOnly) {
        try {
          // Bound updates return void: re-read so normalized backend values
          // (e.g. materialized generation params) reach the UI.
          const refreshed = normalizeSettings(await api.getSettings());
          unrefreshedDefaultModel = null;
          set({ settings: refreshed });
        } catch (error) {
          refreshDidFail = true;
          refreshError = error;
        }
      }
    } catch (error) {
      if (refreshOnly) {
        refreshDidFail = true;
        refreshError = error;
      } else {
        failedWrites = batch;
        writeError = error;
        finalizeFailedWrites();
      }
    } finally {
      flushing = false;
      inFlightBatch = null;
    }

    const pendingModel = pending.defaultModel;
    if (selectorFailureTarget !== null && pendingModel !== undefined) {
      const ownedByNewSelector =
        getPendingSelectorProfile() === pendingModel.llmProfileId;
      if (!ownedByNewSelector) {
        const cleanedPending = cleanupPendingProfileSwitch({
          pendingModel,
          committed: get().settings?.defaultModel ?? null,
          failedTarget: selectorFailureTarget,
        });
        if (cleanedPending === null) {
          const { defaultModel: _droppedPending, ...rest } = pending;
          pending = rest;
        } else if (cleanedPending !== pendingModel) {
          pending = { ...pending, defaultModel: cleanedPending };
        }
      }
    }

    const next = planAfterFlush({
      pending,
      failed,
      failedWrites,
      refreshFailed: refreshDidFail,
    });
    pending = next.pending;
    failed = next.failed;
    refreshFailed = next.refreshFailed;

    const error = hasUpdates(failedWrites)
      ? errorMessage(writeError)
      : refreshDidFail
        ? errorMessage(refreshError)
        : null;

    const hasPending = hasUpdates(pending);
    set({
      saving: false,
      pending: hasPending,
      error,
      writeFailed: hasUpdates(next.failed),
      refreshFailed: next.refreshFailed,
      ...(!error && !rawWriteFailed ? { lastSavedAt: Date.now() } : {}),
    });

    const settledWaiter = inFlightSelectorWaiter;
    inFlightSelectorWaiter = null;
    if (settledWaiter !== null) {
      const outcome: "saved" | "failed" = defaultModelWriteFailed ? "failed" : "saved";
      set({
        profileSwitch: settleProfileSwitch({
          requestId: settledWaiter.requestId,
          latestRequestId: profileSwitchRequestSeq,
          outcome,
          target: settledWaiter.profileId,
          diagnostic: selectorDiagnostic ?? null,
          previousState: get().profileSwitch,
        }),
      });
      settledWaiter.resolve({
        requestId: settledWaiter.requestId,
        profileId: settledWaiter.profileId,
        outcome,
        ...(selectorDiagnostic !== undefined ? { diagnostic: selectorDiagnostic } : {}),
      });
    }

    if (
      !selectorBatch &&
      batch.defaultModel !== undefined &&
      !defaultModelWriteFailed
    ) {
      const currentSwitch = get().profileSwitch;
      const cleared = clearProfileSwitchFailure(currentSwitch);
      if (cleared !== currentSwitch) {
        set({ profileSwitch: cleared });
      }
    }

  }

  // Waits for any in-flight batch, then flushes edits queued so far and
  // resolves only after that batch settles; used for ordered writes and unload.
  async function flushThrough(): Promise<void> {
    while (flushPromise) {
      await flushPromise.catch(() => undefined);
    }
    clearTimer();
    if (!hasUpdates(pending) && !refreshFailed) {
      if (!flushing) {
        set({ pending: false });
      }
      return;
    }
    flushImmediately = false;
    await startFlush().catch(() => undefined);
  }

  return {
    settings: null,
    loading: false,
    saving: false,
    pending: false,
    error: null,
    lastSavedAt: null,
    writeFailed: false,
    refreshFailed: false,
    profileSwitch: IDLE_PROFILE_SWITCH,

    load: async () => {
      if (get().settings || get().loading) {
        return;
      }
      set({ loading: true, error: null });
      try {
        const loaded = normalizeSettings(await backend().getSettings());
        unrefreshedDefaultModel = null;
        set({ settings: loaded, loading: false });
      } catch (error) {
        set({ loading: false, error: errorMessage(error) });
      }
    },

    updateDefaultModel: (args) => {
      queue({ defaultModel: args });
    },

    selectLlmProfile: (profileId) => {
      const base = currentEffectiveDefaultModel();
      if (!base) {
        return Promise.resolve({
          requestId: profileSwitchRequestSeq,
          profileId,
          outcome: "failed",
          diagnostic: "Settings are not loaded.",
        });
      }
      const requestId = ++profileSwitchRequestSeq;
      if (pendingSelectorWaiter !== null) {
        const superseded = pendingSelectorWaiter;
        pendingSelectorWaiter = null;
        superseded.resolve({
          requestId: superseded.requestId,
          profileId: superseded.profileId,
          outcome: "superseded",
        });
      }
      let resolveResult!: (result: ProfileSwitchResult) => void;
      const resultPromise = new Promise<ProfileSwitchResult>((resolve) => {
        resolveResult = resolve;
      });
      pendingSelectorWaiter = { requestId, profileId, resolve: resolveResult };
      set({ profileSwitch: startProfileSwitch(get().profileSwitch, profileId) });
      queue({ defaultModel: withProfileId(base, profileId) }, true);
      return resultPromise;
    },

    dismissProfileSwitchError: () => {
      const current = get().profileSwitch;
      if (current.error === null && current.failedTarget === null) {
        return;
      }
      set({
        profileSwitch: {
          ...current,
          failedTarget: null,
          error: null,
        },
      });
    },

    effectiveDefaultModelArgs: () => currentEffectiveDefaultModel(),

    selectSTTProfile: (id) => queue({ sttProfile: id }),
    selectTTSProfile: (id) => queue({ ttsProfile: id }),
    selectArbiterProfile: (id) => queue({ arbiterProfileId: id }),
    updateArbiterSystemPrompt: (prompt) => queue({ arbiterSystemPrompt: prompt }),
    updateArbiterRetortPrompt: (prompt) => queue({ arbiterRetortPrompt: prompt }),
    updateTTSVoice: (voice) => queue({ ttsVoice: voice }),
    updateBargeIn: (enabled) => queue({ bargeIn: enabled }),
    updateNoiseSuppression: (enabled) => queue({ noiseSuppression: enabled }),
    updateNoiseSuppressionDb: (db) => queue({ noiseSuppressionDb: db }),
    updateMicSensitivityDb: (db) => queue({ micSensitivityDb: db }),
    updateFragmentSilenceMs: (ms) => queue({ fragmentSilenceMs: ms }),
    updateSendSilenceMs: (ms) => queue({ sendSilenceMs: ms }),

    persistDictationDelays: async (fragmentMs, sendMs) => {
      if (fragmentMs <= 0 || sendMs <= 0 || sendMs < fragmentMs) {
        return;
      }
      // Queue both valid values as one latest-wins pair; write ordering is
      // decided when the batch runs against the then-committed pair.
      queue({ fragmentSilenceMs: fragmentMs, sendSilenceMs: sendMs });
    },
    updateTTSPhraseLimitRunes: (runes) => queue({ ttsPhraseLimitRunes: runes }),
    updatePreserveThinking: (enabled) => queue({ preserveThinking: enabled }),
    updateMicrophoneEnabled: (enabled) => queue({ microphoneEnabled: enabled }, true),
    updateLilyVoiceEnabled: (enabled) => queue({ lilyVoiceEnabled: enabled }, true),
    updatePlaybackVolume: (volume) => queue({ playbackVolume: volume }),
    updateAudioInputDevice: (id) => queue({ audioInputDevice: id }),
    updateAudioOutputDevice: (id) => queue({ audioOutputDevice: id }),

    retrySave: () => {
      if (flushing || (!hasUpdates(failed) && !refreshFailed && !hasUpdates(pending))) {
        return;
      }
      pending = mergeUpdates(failed, pending);
      failed = null;
      lastEditAt = Date.now();
      set({ error: null, pending: true, writeFailed: false, refreshFailed: false });
      void flush();
    },

    flushPending: async () => {
      await flushThrough();
    },

    // Hides only the error text; writeFailed/refreshFailed keep the status and Retry.
    dismissError: () => set({ error: null }),
  };
  });
}
