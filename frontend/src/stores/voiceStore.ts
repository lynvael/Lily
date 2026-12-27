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

const MIC_INTENT_SEQUENCE_KEY = "lily.micIntentSequence";

function readStoredSequence(): number {
  try {
    if (typeof window === "undefined") {
      return 0;
    }
    const raw = window.localStorage.getItem(MIC_INTENT_SEQUENCE_KEY);
    if (!raw) {
      return 0;
    }
    const parsed = Number(raw);
    return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : 0;
  } catch {
    return 0;
  }
}

let lastMicIntentSequence = readStoredSequence();

/**
 * One controlling renderer (the main window; the Journal window has no voice
 * controls). The high-water mark is persisted in localStorage and floored by
 * a timestamp-derived value so a main renderer reload still exceeds the
 * backend's last accepted sequence without extra infrastructure.
 */
function nextMicIntentSequence(): number {
  let next = Math.max(lastMicIntentSequence + 1, Date.now() * 1000);
  if (!Number.isSafeInteger(next) || next <= 0) {
    next = lastMicIntentSequence + 1;
  }
  lastMicIntentSequence = next;
  try {
    if (typeof window !== "undefined") {
      window.localStorage.setItem(MIC_INTENT_SEQUENCE_KEY, String(next));
    }
  } catch {
    // Best effort; the timestamp floor still guards a reload.
  }
  return next;
}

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
  /** Actual microphone state from voice.state/getVoiceStatus. */
  micEnabled: boolean;
  /**
   * Logical microphone intent: true while the user wants the mic on,
   * including while an asynchronous open is pending.
   */
  micDesired: boolean;
  /** Conversation the voice session should target while micDesired is true. */
  desiredConversationId: string | null;
  /** Conversation the voice session currently targets (from voice.state). */
  conversationId: string | null;
  loading: boolean;
  busy: boolean;
  /** Error of the last getVoiceStatus request (the only voice error with Retry). */
  statusError: string | null;
  /** Error reported by voice.state or a mic intent call. */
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
  enableMic: (conversationId: string) => Promise<boolean>;
  /**
   * Returns a promise when a conversation switch must wait for the latest
   * authoritative voice intent ack, or null when switching is already safe.
   */
  guardConversationTarget: (conversationId: string) => Promise<boolean> | null;
  disableMic: () => Promise<boolean>;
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

type MicIntentAttempt = {
  sequence: number;
  target: string;
  desired: boolean;
  settled: boolean;
  applied: boolean | null;
  promise: Promise<boolean>;
};

export const useVoiceStore = create<VoiceStoreState>()((set, get) => {
  let monitorToken = 0;
  let currentMicIntentSequence = 0;
  let latestIntentAttempt: MicIntentAttempt | null = null;
  let activeMicIntents = 0;
  let navigationGuardSeq = 0;

  const beginMicIntent = (): void => {
    activeMicIntents += 1;
    set({ busy: true });
  };

  const endMicIntent = (): void => {
    activeMicIntents -= 1;
    if (activeMicIntents === 0) {
      set({ busy: false });
    }
  };

  const latestCurrentAttempt = (): MicIntentAttempt | null => {
    const attempt = latestIntentAttempt;
    if (!attempt || attempt.sequence !== currentMicIntentSequence) {
      return null;
    }
    return attempt;
  };

  const isTargetReady = (target: string): boolean => {
    const state = get();
    if (!state.micDesired || state.desiredConversationId !== target) {
      return false;
    }
    const attempt = latestCurrentAttempt();
    if (attempt && !attempt.settled) {
      return false;
    }
    if (attempt && attempt.desired && attempt.applied === true && attempt.target === target) {
      return true;
    }
    return state.micEnabled && state.conversationId === target;
  };

  const isOffReady = (): boolean => {
    const state = get();
    if (state.micDesired) {
      return false;
    }
    const attempt = latestCurrentAttempt();
    if (attempt && !attempt.settled) {
      return false;
    }
    if (attempt && attempt.desired === false) {
      return attempt.applied === true;
    }
    return !state.micEnabled;
  };

  const issueMicIntent = (target: string, desired: boolean): Promise<boolean> => {
    const sequence = nextMicIntentSequence();
    currentMicIntentSequence = sequence;
    beginMicIntent();
    const promise = (async (): Promise<boolean> => {
      try {
        const applied = await getBackend().setMicIntent(sequence, target);
        if (sequence !== currentMicIntentSequence) {
          return false;
        }
        const state = get();
        if (applied === true) {
          if (desired) {
            if (!state.micDesired || state.desiredConversationId !== target) {
              return false;
            }
            return true;
          }
          if (state.micDesired) {
            return false;
          }
          return true;
        }
        // A false ack means the intent was stale/superseded, not applied.
        if (desired) {
          if (state.micEnabled && state.conversationId) {
            set({ desiredConversationId: state.conversationId });
          } else {
            set({ micDesired: false, desiredConversationId: null });
          }
        }
        return false;
      } catch (error) {
        if (sequence !== currentMicIntentSequence) {
          return false;
        }
        const message = errorMessage(error);
        const state = get();
        if (desired) {
          if (state.micEnabled && state.conversationId) {
            set({ error: message, desiredConversationId: state.conversationId });
          } else {
            set({ error: message, micDesired: false, desiredConversationId: null });
          }
        } else if (state.micEnabled && state.conversationId) {
          set({
            error: message,
            micDesired: true,
            desiredConversationId: state.conversationId,
          });
        } else {
          set({ error: message });
        }
        return false;
      } finally {
        endMicIntent();
      }
    })();
    const attempt: MicIntentAttempt = {
      sequence,
      target,
      desired,
      settled: false,
      applied: null,
      promise,
    };
    void promise.then((result) => {
      attempt.settled = true;
      attempt.applied = result;
    });
    latestIntentAttempt = attempt;
    return promise;
  };

  const ensureConversationTarget = async (
    target: string,
    guardSeq: number,
  ): Promise<boolean> => {
    for (;;) {
      if (guardSeq !== navigationGuardSeq) {
        return false;
      }
      const state = get();
      if (!state.available) {
        return true;
      }
      if (!state.micDesired) {
        const pending = latestCurrentAttempt();
        if (pending && !pending.settled) {
          await pending.promise;
          if (guardSeq !== navigationGuardSeq) {
            return false;
          }
          continue;
        }
        if (isOffReady()) {
          return true;
        }
        if (state.micEnabled) {
          const attempt = latestCurrentAttempt();
          if (attempt && attempt.desired === false && attempt.applied === false) {
            return false;
          }
          const ok = await issueMicIntent("", false);
          if (guardSeq !== navigationGuardSeq) {
            return false;
          }
          if (!ok && !get().micDesired) {
            return false;
          }
          continue;
        }
        return false;
      }
      if (state.desiredConversationId !== target) {
        set({ desiredConversationId: target, error: null });
        const ok = await issueMicIntent(target, true);
        if (guardSeq !== navigationGuardSeq) {
          return false;
        }
        if (!ok) {
          if (!get().micDesired) {
            continue;
          }
          return false;
        }
        continue;
      }
      if (isTargetReady(target)) {
        return true;
      }
      const pending = latestCurrentAttempt();
      if (pending && !pending.settled) {
        const ok = await pending.promise;
        if (guardSeq !== navigationGuardSeq) {
          return false;
        }
        if (!ok && get().micDesired) {
          return false;
        }
        continue;
      }
      set({ error: null });
      const ok = await issueMicIntent(target, true);
      if (guardSeq !== navigationGuardSeq) {
        return false;
      }
      if (!ok) {
        if (!get().micDesired) {
          continue;
        }
        return false;
      }
    }
  };

  return {
    state: "idle",
    available: false,
    statusLoaded: false,
    micEnabled: false,
    micDesired: false,
    desiredConversationId: null,
    conversationId: null,
    loading: false,
    busy: false,
    statusError: null,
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
          micDesired: status.micEnabled,
          desiredConversationId: null,
          loading: false,
          statusLoaded: true,
          statusError: null,
          error: null,
        });
      } catch (error) {
        set({
          loading: false,
          statusLoaded: true,
          available: false,
          statusError: errorMessage(error),
          error: null,
        });
      }
    },

    enableMic: async (conversationId) => {
      if (!conversationId) {
        set({ error: "Select or create a conversation first." });
        return false;
      }
      if (!get().available) {
        set({ error: "Voice is unavailable in this build." });
        return false;
      }
      set({ micDesired: true, desiredConversationId: conversationId, error: null });
      return issueMicIntent(conversationId, true);
    },

    guardConversationTarget: (conversationId) => {
      const state = get();
      if (!state.available) {
        return null;
      }
      if (!state.micDesired) {
        if (isOffReady()) {
          return null;
        }
        const attempt = latestCurrentAttempt();
        if (attempt && attempt.desired === false && attempt.settled && attempt.applied === false) {
          return Promise.resolve(false);
        }
        const guardSeq = ++navigationGuardSeq;
        return ensureConversationTarget(conversationId, guardSeq);
      }
      if (isTargetReady(conversationId)) {
        return null;
      }
      const guardSeq = ++navigationGuardSeq;
      return ensureConversationTarget(conversationId, guardSeq);
    },

    disableMic: async () => {
      if (!get().available) {
        set({ error: "Voice is unavailable in this build." });
        return false;
      }
      set({ micDesired: false, desiredConversationId: null, error: null });
      return issueMicIntent("", false);
    },

    setVolume: async (volume) => {
      const next = clampVolume(volume);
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
      const attempt = latestCurrentAttempt();
      const autoDisabled =
        !event.micEnabled && Boolean(event.error) && (!attempt || attempt.settled);
      set((current) => ({
        state: event.state,
        micEnabled: event.micEnabled,
        conversationId: event.conversationId || current.conversationId,
        ...(autoDisabled ? { micDesired: false, desiredConversationId: null } : {}),
        loading: false,
        statusLoaded: true,
        error: event.error ?? null,
        interruption:
          event.state === "idle" || event.state === "listening" ? null : current.interruption,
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
