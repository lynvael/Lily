import { create } from "zustand";
import {
  getBackend,
  type VoiceInterruptionEvent,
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

  loadStatus: () => Promise<void>;
  enableMic: (conversationId: string) => Promise<void>;
  disableMic: () => Promise<void>;
  setVolume: (volume: number) => Promise<void>;
  applyStateEvent: (event: VoiceStateEvent) => void;
  applyTranscript: (event: VoiceTranscriptEvent) => void;
  applyInterruption: (event: VoiceInterruptionEvent) => void;
  dismissError: () => void;
}

export const useVoiceStore = create<VoiceStoreState>()((set, get) => ({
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

  dismissError: () => set({ error: null }),
}));
