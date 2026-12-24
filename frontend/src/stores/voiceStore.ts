import { create } from "zustand";
import {
  getBackend,
  type AudioDevices,
  type VoiceInterruptionEvent,
  type VoiceMicLevelEvent,
  type VoiceState,
  type VoiceStateEvent,
  type VoiceTranscriptEvent,
} from "../lib/backend";
import { errorMessage } from "../lib/utils";

function clampVolume(volume: number): number {
  if (!Number.isFinite(volume)) {
    return 1;
  }
  return Math.min(1, Math.max(0, volume));
}

function clampLevel(level: number): number {
  if (!Number.isFinite(level)) {
    return 0;
  }
  return Math.min(1, Math.max(0, level));
}

interface VoiceStoreState {
  state: VoiceState;
  /** False without cgo/audio adapters (server/headless) or missing bindings. */
  available: boolean;
  /** True once the first getVoiceStatus call settled (success or failure). */
  statusLoaded: boolean;
  micEnabled: boolean;
  /** Live playback volume in [0, 1]. */
  volume: number;
  /** Conversation the voice session currently targets (from voice.state). */
  conversationId: string | null;
  loading: boolean;
  busy: boolean;
  error: string | null;
  lastTranscript: string | null;
  interruption: VoiceInterruptionEvent | null;
  /** Audio device lists from getAudioDevices; null until loaded. */
  devices: AudioDevices | null;
  devicesLoading: boolean;
  /** True once the first loadAudioDevices call settled (success or failure). */
  devicesLoaded: boolean;
  devicesError: string | null;
  /** Live mic level in [0, 1] from voice.micLevel. */
  micLevel: number;
  /** Error reported by the mic monitor start or a voice.micLevel event. */
  monitorError: string | null;

  loadStatus: () => Promise<void>;
  enableMic: (conversationId: string) => Promise<void>;
  disableMic: () => Promise<void>;
  setVolume: (volume: number) => Promise<void>;
  applyStateEvent: (event: VoiceStateEvent) => void;
  applyTranscript: (event: VoiceTranscriptEvent) => void;
  applyInterruption: (event: VoiceInterruptionEvent) => void;
  loadAudioDevices: () => Promise<void>;
  applyMicLevel: (event: VoiceMicLevelEvent) => void;
  startMicMonitor: (deviceId: string) => Promise<void>;
  stopMicMonitor: () => Promise<void>;
  dismissError: () => void;
}

export const useVoiceStore = create<VoiceStoreState>()((set, get) => {
  let monitorToken = 0;

  return {
    state: "idle",
    available: false,
    statusLoaded: false,
    micEnabled: false,
    volume: 1,
    conversationId: null,
    loading: false,
    busy: false,
    error: null,
    lastTranscript: null,
    interruption: null,
    devices: null,
    devicesLoading: false,
    devicesLoaded: false,
    devicesError: null,
    micLevel: 0,
    monitorError: null,

    loadStatus: async () => {
      set({ loading: true });
      try {
        const status = await getBackend().getVoiceStatus();
        set({
          state: status.state,
          available: status.available,
          micEnabled: status.micEnabled,
          volume: clampVolume(status.volume),
          loading: false,
          statusLoaded: true,
          error: null,
        });
      } catch (error) {
        set({
          loading: false,
          statusLoaded: true,
          available: false,
          error: errorMessage(error),
        });
      }
    },

    enableMic: async (conversationId) => {
      if (!conversationId) {
        set({ error: "Select or create a conversation first." });
        return;
      }
      if (!get().available) {
        set({ error: "Voice is unavailable in this build." });
        return;
      }
      set({ busy: true, error: null });
      try {
        await getBackend().enableMic(conversationId);
      } catch (error) {
        set({ error: errorMessage(error) });
      } finally {
        set({ busy: false });
      }
    },

    disableMic: async () => {
      if (!get().available) {
        set({ error: "Voice is unavailable in this build." });
        return;
      }
      set({ busy: true, error: null });
      try {
        await getBackend().disableMic();
      } catch (error) {
        set({ error: errorMessage(error) });
      } finally {
        set({ busy: false });
      }
    },

    setVolume: async (volume) => {
      const next = clampVolume(volume);
      set({ volume: next });
      if (!get().available) {
        return;
      }
      try {
        await getBackend().setVoiceVolume(next);
      } catch (error) {
        set({ error: errorMessage(error) });
      }
    },

    applyStateEvent: (event) => {
      set((state) => ({
        state: event.state,
        micEnabled: event.micEnabled,
        conversationId: event.conversationId || state.conversationId,
        loading: false,
        statusLoaded: true,
        error: event.error ?? null,
        interruption:
          event.state === "idle" || event.state === "listening" ? null : state.interruption,
      }));
    },

    applyTranscript: (event) => {
      if (!event.conversationId) {
        return;
      }
      if (event.conversationId !== get().conversationId) {
        return;
      }
      set({ lastTranscript: event.text });
    },

    applyInterruption: (event) => {
      const target = get().conversationId;
      if (!event.conversationId || (target && event.conversationId !== target)) {
        return;
      }
      set({ interruption: event });
    },

    loadAudioDevices: async () => {
      if (get().devicesLoading) {
        return;
      }
      set({ devicesLoading: true, devicesError: null });
      try {
        const devices = await getBackend().getAudioDevices();
        set({ devices, devicesLoading: false, devicesLoaded: true, devicesError: null });
      } catch (error) {
        set({
          devicesLoading: false,
          devicesLoaded: true,
          devicesError: errorMessage(error),
        });
      }
    },

    applyMicLevel: (event) => {
      if (event.error) {
        set({ monitorError: event.error, micLevel: 0 });
        return;
      }
      set({ micLevel: clampLevel(event.level), monitorError: null });
    },

    startMicMonitor: async (deviceId) => {
      const token = ++monitorToken;
      set({ monitorError: null, micLevel: 0 });
      try {
        await getBackend().startMicMonitor(deviceId);
      } catch (error) {
        if (token !== monitorToken) {
          return;
        }
        set({ monitorError: errorMessage(error), micLevel: 0 });
      }
    },

    stopMicMonitor: async () => {
      monitorToken += 1;
      set({ micLevel: 0, monitorError: null });
      try {
        await getBackend().stopMicMonitor();
      } catch {
        // Best-effort stop on tab switch/unmount; there is no surface for this error.
      }
    },

    dismissError: () => set({ error: null }),
  };
});
