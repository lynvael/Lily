import { create } from "zustand";
import {
  getBackend,
  type Settings,
  type UpdateDefaultModelArgs,
} from "../lib/backend";
import {
  DEFAULT_LILY_VOICE_ENABLED,
  DEFAULT_MICROPHONE_ENABLED,
  DEFAULT_PRESERVE_THINKING,
} from "../lib/defaults";
import { errorMessage } from "../lib/utils";
import {
  applySuccessfulCapabilities,
  hasUpdates,
  mergeUpdates,
  planAfterFlush,
  runSettingsOperations,
  type PendingUpdates,
  type SettingsOperations,
} from "./settingsSave";

/** All settings edits are debounced 300 ms after the last change (no Save button). */
export const SETTINGS_SAVE_DEBOUNCE_MS = 300;

function normalizeSettings(settings: Settings): Settings {
  return {
    ...settings,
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

interface SettingsState {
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

  load: () => Promise<void>;
  updateDefaultModel: (args: UpdateDefaultModelArgs) => void;
  selectSTTProfile: (id: string) => void;
  selectTTSProfile: (id: string) => void;
  selectArbiterProfile: (id: string) => void;
  updateArbiterSystemPrompt: (prompt: string) => void;
  updateArbiterRetortPrompt: (prompt: string) => void;
  updateTTSVoice: (voice: string) => void;
  updateBargeIn: (enabled: boolean) => void;
  updateNoiseSuppression: (enabled: boolean) => void;
  updateNoiseSuppressionDb: (db: number) => void;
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

export const useSettingsStore = create<SettingsState>()((set, get) => {
  let debounceTimer: ReturnType<typeof setTimeout> | null = null;
  let pending: PendingUpdates = {};
  let failed: PendingUpdates | null = null;
  let refreshFailed = false;
  let lastEditAt = 0;
  let flushing = false;
  let flushImmediately = false;

  const clearTimer = (): void => {
    if (debounceTimer !== null) {
      clearTimeout(debounceTimer);
      debounceTimer = null;
    }
  };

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
  async function flush(): Promise<void> {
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

    try {
      const backend = getBackend();
      const operations: SettingsOperations = {
        defaultModel: (args) => backend.updateDefaultModel(args),
        sttProfile: (id) => backend.selectSTTProfile(id),
        ttsProfile: (id) => backend.selectTTSProfile(id),
        arbiterProfileId: (id) => backend.selectArbiterProfile(id),
        arbiterSystemPrompt: (prompt) => backend.updateArbiterSystemPrompt(prompt),
        arbiterRetortPrompt: (prompt) => backend.updateArbiterRetortPrompt(prompt),
        ttsVoice: (voice) => backend.updateTTSVoice(voice),
        bargeIn: (enabled) => backend.updateBargeIn(enabled),
        noiseSuppression: (enabled) => backend.updateNoiseSuppression(enabled),
        noiseSuppressionDb: (db) => backend.updateNoiseSuppressionDb(db),
        ttsPhraseLimitRunes: (runes) => backend.updateTTSPhraseLimitRunes(runes),
        preserveThinking: (enabled) => backend.updatePreserveThinking(enabled),
        microphoneEnabled: (enabled) => backend.updateMicrophoneEnabled(enabled),
        lilyVoiceEnabled: (enabled) => backend.updateLilyVoiceEnabled(enabled),
        playbackVolume: (volume) => backend.updatePlaybackVolume(volume),
        audioInputDevice: (id) => backend.selectAudioInputDevice(id),
        audioOutputDevice: (id) => backend.selectAudioOutputDevice(id),
      };

      const outcome = await runSettingsOperations(batch, operations);
      failedWrites = outcome.failed;
      writeError = outcome.firstError;

      const currentSettings = get().settings;
      if (currentSettings) {
        const patched = applySuccessfulCapabilities(currentSettings, batch, failedWrites);
        if (patched !== currentSettings) {
          set({ settings: patched });
        }
      }

      if (outcome.succeeded || refreshOnly) {
        try {
          // Bound updates return void: re-read so normalized backend values
          // (e.g. materialized generation params) reach the UI.
          set({ settings: normalizeSettings(await backend.getSettings()) });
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
      }
    } finally {
      flushing = false;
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
      ...(error ? {} : { lastSavedAt: Date.now() }),
    });

    if (hasPending) {
      if (flushImmediately) {
        flushImmediately = false;
        void flush();
      } else {
        const remaining = Math.max(0, SETTINGS_SAVE_DEBOUNCE_MS - (Date.now() - lastEditAt));
        schedule(remaining);
      }
    }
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

    load: async () => {
      if (get().settings || get().loading) {
        return;
      }
      set({ loading: true, error: null });
      try {
        set({ settings: normalizeSettings(await getBackend().getSettings()), loading: false });
      } catch (error) {
        set({ loading: false, error: errorMessage(error) });
      }
    },

    updateDefaultModel: (args) => queue({ defaultModel: args }),
    selectSTTProfile: (id) => queue({ sttProfile: id }),
    selectTTSProfile: (id) => queue({ ttsProfile: id }),
    selectArbiterProfile: (id) => queue({ arbiterProfileId: id }),
    updateArbiterSystemPrompt: (prompt) => queue({ arbiterSystemPrompt: prompt }),
    updateArbiterRetortPrompt: (prompt) => queue({ arbiterRetortPrompt: prompt }),
    updateTTSVoice: (voice) => queue({ ttsVoice: voice }),
    updateBargeIn: (enabled) => queue({ bargeIn: enabled }),
    updateNoiseSuppression: (enabled) => queue({ noiseSuppression: enabled }),
    updateNoiseSuppressionDb: (db) => queue({ noiseSuppressionDb: db }),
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
      if (flushing) {
        return;
      }
      await flush();
    },

    // Hides only the error text; writeFailed/refreshFailed keep the status and Retry.
    dismissError: () => set({ error: null }),
  };
});
