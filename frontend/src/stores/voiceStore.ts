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
import {
  autoDisableClearsDesired,
  intentDirection,
  interruptionAfterStateEvent,
  resolveAppliedMicAck,
  resolveRejectedMicAck,
  statusErrorPatch,
  statusResponseDisposition,
  statusSuccessPatch,
  type MicIntentDirection,
} from "./voiceLifecycle";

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
  /** Assistant message whose speech is currently playing, if any. */
  playbackMessageId: string | null;
  /** Error of the last stopPlayback request (dismiss-only). */
  playbackError: string | null;
  /** Latest unsettled microphone intent direction; null when none is pending. */
  pendingIntentDirection: MicIntentDirection | null;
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
  stopPlayback: (messageId: string) => Promise<void>;
  applyStateEvent: (event: VoiceStateEvent) => void;
  applyTranscript: (event: VoiceTranscriptEvent) => void;
  applyInterruption: (event: VoiceInterruptionEvent) => void;
  loadAudioDevices: () => Promise<void>;
  applyMicLevel: (event: VoiceMicLevelEvent) => void;
  startMicMonitor: (deviceId: string) => Promise<void>;
  stopMicMonitor: () => Promise<void>;
  dismissError: () => void;
  dismissPlaybackError: () => void;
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
  let stateEventVersion = 0;
  let lifecycleRevision = 0;
  let statusRequestSeq = 0;
  let playbackStopSeq = 0;

  const beginMicIntent = (direction: MicIntentDirection): void => {
    activeMicIntents += 1;
    set({ busy: true, pendingIntentDirection: direction });
  };

  const endMicIntent = (sequence: number): void => {
    activeMicIntents -= 1;
    const patch: Partial<VoiceStoreState> = {};
    if (activeMicIntents === 0) {
      patch.busy = false;
    }
    if (latestIntentAttempt?.sequence === sequence) {
      patch.pendingIntentDirection = null;
    }
    if (Object.keys(patch).length > 0) {
      set(patch);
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
    lifecycleRevision += 1;
    const issuedEventVersion = stateEventVersion;
    const attempt: MicIntentAttempt = {
      sequence,
      target,
      desired,
      settled: false,
      applied: null,
      promise: Promise.resolve(false),
    };
    latestIntentAttempt = attempt;
    beginMicIntent(intentDirection(desired));

    const promise = (async (): Promise<boolean> => {
      try {
        const applied = await getBackend().setMicIntent(sequence, target);
        if (applied === true) {
          const current = get();
          const resolution = resolveAppliedMicAck({
            sequence,
            currentSequence: currentMicIntentSequence,
            desired,
            target,
            issuedEventVersion,
            eventVersion: stateEventVersion,
            micEnabled: current.micEnabled,
            conversationId: current.conversationId,
            micDesired: current.micDesired,
            desiredConversationId: current.desiredConversationId,
          });
          if (resolution.stale) {
            return false;
          }
          if (Object.keys(resolution.patch).length > 0) {
            set(resolution.patch);
          }
          return resolution.applied;
        }
        const current = get();
        const rejected = resolveRejectedMicAck({
          sequence,
          currentSequence: currentMicIntentSequence,
          micEnabled: current.micEnabled,
          conversationId: current.conversationId,
        });
        if (!rejected.stale && Object.keys(rejected.patch).length > 0) {
          set(rejected.patch);
        }
        return false;
      } catch (error) {
        const current = get();
        const rejected = resolveRejectedMicAck({
          sequence,
          currentSequence: currentMicIntentSequence,
          micEnabled: current.micEnabled,
          conversationId: current.conversationId,
        });
        if (!rejected.stale) {
          set({ ...rejected.patch, error: errorMessage(error) });
        }
        return false;
      } finally {
        endMicIntent(sequence);
      }
    })();
    attempt.promise = promise;
    void promise.then((result) => {
      attempt.settled = true;
      attempt.applied = result;
    });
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
    playbackMessageId: null,
    playbackError: null,
    pendingIntentDirection: null,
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
      const requestSequence = ++statusRequestSeq;
      const startRevision = lifecycleRevision;
      set({ loading: true });
      try {
        const status = await getBackend().getVoiceStatus();
        const disposition = statusResponseDisposition({
          requestSequence,
          currentRequestSequence: statusRequestSeq,
          startRevision,
          currentRevision: lifecycleRevision,
        });
        if (disposition === "superseded") {
          return;
        }
        if (disposition === "stale") {
          set({ loading: false });
          return;
        }
        set(statusSuccessPatch(status));
      } catch (error) {
        const disposition = statusResponseDisposition({
          requestSequence,
          currentRequestSequence: statusRequestSeq,
          startRevision,
          currentRevision: lifecycleRevision,
        });
        if (disposition === "superseded") {
          return;
        }
        if (disposition === "stale") {
          set({ loading: false });
          return;
        }
        set(statusErrorPatch(errorMessage(error)));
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

    stopPlayback: async (messageId) => {
      if (!messageId) {
        return;
      }
      const attempt = ++playbackStopSeq;
      set({ playbackError: null });
      try {
        await getBackend().stopPlayback(messageId);
      } catch (error) {
        if (attempt !== playbackStopSeq) {
          return;
        }
        set({ playbackError: errorMessage(error) });
      }
    },

    applyStateEvent: (event) => {
      lifecycleRevision += 1;
      stateEventVersion += 1;
      set((current) => {
        const clearDesired = autoDisableClearsDesired({
          micDesired: current.micDesired,
          eventMicEnabled: event.micEnabled,
          pendingIntentDirection: current.pendingIntentDirection,
        });
        return {
          state: event.state,
          micEnabled: event.micEnabled,
          conversationId: event.conversationId || current.conversationId,
          playbackMessageId: event.playbackMessageId || null,
          ...(clearDesired ? { micDesired: false, desiredConversationId: null } : {}),
          loading: false,
          statusLoaded: true,
          error: event.error ?? null,
          interruption: interruptionAfterStateEvent(current.interruption, event.state),
        };
      });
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
      set({ monitorError: null });
      try {
        await getBackend().startMicMonitor(deviceId);
      } catch (error) {
        if (token !== monitorToken) {
          return;
        }
        set({ monitorError: errorMessage(error) });
      }
    },

    stopMicMonitor: async () => {
      monitorToken += 1;
      set({ monitorError: null });
      try {
        await getBackend().stopMicMonitor();
      } catch {
        // Best-effort stop on tab switch/unmount; there is no surface for this error.
      }
    },

    dismissError: () => set({ error: null }),
    dismissPlaybackError: () => set({ playbackError: null }),
  };
});
