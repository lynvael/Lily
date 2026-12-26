import { create } from "zustand";
import {
  getBackend,
  type Settings,
  type UpdateDefaultModelArgs,
} from "../lib/backend";
import { DEFAULT_PRESERVE_THINKING } from "../lib/defaults";
import { errorMessage } from "../lib/utils";

/** All settings edits are debounced 300 ms after the last change (no Save button). */
export const SETTINGS_SAVE_DEBOUNCE_MS = 300;

interface PendingUpdates {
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
  ttsPhraseLimitRunes?: number;
  preserveThinking?: boolean;
  playbackVolume?: number;
  audioInputDevice?: string;
  audioOutputDevice?: string;
}

function hasUpdates(updates: PendingUpdates | null): updates is PendingUpdates {
  return updates !== null && Object.keys(updates).length > 0;
}

function normalizeSettings(settings: Settings): Settings {
  return typeof settings.preserveThinking === "boolean"
    ? settings
    : { ...settings, preserveThinking: DEFAULT_PRESERVE_THINKING };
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
  let lastEditAt = 0;
  let flushing = false;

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

  function queue(patch: PendingUpdates): void {
    // A failed batch is retried together with the next edit (latest value wins).
    pending = failed ? { ...failed, ...pending, ...patch } : { ...pending, ...patch };
    failed = null;
    lastEditAt = Date.now();
    set({ pending: true, error: null });
    schedule(SETTINGS_SAVE_DEBOUNCE_MS);
  }

  // Serialized flush: only one batch runs at a time, so the last edit wins and
  // GetSettings re-reads never race with an older response.
  async function flush(): Promise<void> {
    clearTimer();
    if (flushing) {
      return;
    }
    if (!hasUpdates(pending)) {
      set({ pending: false });
      return;
    }

    const batch = pending;
    pending = {};
    flushing = true;
    set({ saving: true, pending: true, error: null });

    let firstError: string | null = null;
    let anySucceeded = false;

    try {
      const backend = getBackend();
      const attempt = async (call: () => Promise<void>): Promise<void> => {
        try {
          await call();
          anySucceeded = true;
        } catch (error) {
          firstError ??= errorMessage(error);
        }
      };

      if (batch.defaultModel) {
        const args = batch.defaultModel;
        await attempt(() => backend.updateDefaultModel(args));
      }
      if (batch.sttProfile !== undefined) {
        const id = batch.sttProfile;
        await attempt(() => backend.selectSTTProfile(id));
      }
      if (batch.ttsProfile !== undefined) {
        const id = batch.ttsProfile;
        await attempt(() => backend.selectTTSProfile(id));
      }
      if (batch.arbiterProfileId !== undefined) {
        const id = batch.arbiterProfileId;
        await attempt(() => backend.selectArbiterProfile(id));
      }
      if (batch.arbiterSystemPrompt !== undefined) {
        const prompt = batch.arbiterSystemPrompt;
        await attempt(() => backend.updateArbiterSystemPrompt(prompt));
      }
      if (batch.arbiterRetortPrompt !== undefined) {
        const prompt = batch.arbiterRetortPrompt;
        await attempt(() => backend.updateArbiterRetortPrompt(prompt));
      }
      if (batch.ttsVoice !== undefined) {
        const voice = batch.ttsVoice;
        await attempt(() => backend.updateTTSVoice(voice));
      }
      if (batch.bargeIn !== undefined) {
        const enabled = batch.bargeIn;
        await attempt(() => backend.updateBargeIn(enabled));
      }
      if (batch.noiseSuppression !== undefined) {
        const enabled = batch.noiseSuppression;
        await attempt(() => backend.updateNoiseSuppression(enabled));
      }
      if (batch.noiseSuppressionDb !== undefined) {
        const db = batch.noiseSuppressionDb;
        await attempt(() => backend.updateNoiseSuppressionDb(db));
      }
      if (batch.ttsPhraseLimitRunes !== undefined) {
        const runes = batch.ttsPhraseLimitRunes;
        await attempt(() => backend.updateTTSPhraseLimitRunes(runes));
      }
      if (batch.preserveThinking !== undefined) {
        const enabled = batch.preserveThinking;
        await attempt(() => backend.updatePreserveThinking(enabled));
      }
      if (batch.playbackVolume !== undefined) {
        const volume = batch.playbackVolume;
        await attempt(() => backend.updatePlaybackVolume(volume));
      }
      if (batch.audioInputDevice !== undefined) {
        const id = batch.audioInputDevice;
        await attempt(() => backend.selectAudioInputDevice(id));
      }
      if (batch.audioOutputDevice !== undefined) {
        const id = batch.audioOutputDevice;
        await attempt(() => backend.selectAudioOutputDevice(id));
      }

      if (anySucceeded) {
        try {
          // Bound updates return void: re-read so normalized backend values
          // (e.g. materialized generation params) reach the UI.
          set({ settings: normalizeSettings(await backend.getSettings()) });
        } catch (error) {
          firstError ??= errorMessage(error);
        }
      }
    } catch (error) {
      firstError ??= errorMessage(error);
    } finally {
      flushing = false;
    }

    if (firstError) {
      if (hasUpdates(pending)) {
        // Edits arrived while saving: retry failed fields together with them.
        pending = { ...batch, ...pending };
      } else {
        failed = { ...batch, ...(failed ?? {}) };
      }
    }

    const hasPending = hasUpdates(pending);
    set({
      saving: false,
      pending: hasPending,
      error: firstError,
      ...(firstError ? {} : { lastSavedAt: Date.now() }),
    });

    if (hasPending) {
      const remaining = Math.max(0, SETTINGS_SAVE_DEBOUNCE_MS - (Date.now() - lastEditAt));
      schedule(remaining);
    }
  }

  return {
    settings: null,
    loading: false,
    saving: false,
    pending: false,
    error: null,
    lastSavedAt: null,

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
    updatePlaybackVolume: (volume) => queue({ playbackVolume: volume }),
    updateAudioInputDevice: (id) => queue({ audioInputDevice: id }),
    updateAudioOutputDevice: (id) => queue({ audioOutputDevice: id }),

    retrySave: () => {
      if (flushing || (!failed && !hasUpdates(pending))) {
        return;
      }
      pending = { ...(failed ?? {}), ...pending };
      failed = null;
      lastEditAt = Date.now();
      set({ error: null, pending: true });
      void flush();
    },

    flushPending: async () => {
      if (flushing) {
        return;
      }
      await flush();
    },

    dismissError: () => set({ error: null }),
  };
});
