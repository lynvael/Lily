import type {
  InterruptionDecision,
  VoiceDraft,
  VoiceInterruptionEvent,
  VoiceMicLevelEvent,
  VoiceState,
  VoiceStatus,
} from "../../shared/api/backend";
import {
  MAX_MIC_SENSITIVITY_DB,
  MIN_MIC_SENSITIVITY_DB,
} from "../../shared/api/defaults.ts";

export type MicIntentDirection = "enable" | "disable";

export function intentDirection(desired: boolean): MicIntentDirection {
  return desired ? "enable" : "disable";
}

export interface MicLifecyclePatch {
  micEnabled?: boolean;
  micDesired?: boolean;
}

export interface AppliedMicAckInput {
  sequence: number;
  currentSequence: number;
  desired: boolean;
  issuedEventVersion: number;
  eventVersion: number;
  micEnabled: boolean;
  micDesired: boolean;
}

export interface AppliedMicAckResolution {
  stale: boolean;
  applied: boolean;
  patch: MicLifecyclePatch;
}

export function resolveAppliedMicAck(
  input: AppliedMicAckInput,
): AppliedMicAckResolution {
  if (input.sequence !== input.currentSequence) {
    return { stale: true, applied: false, patch: {} };
  }

  if (input.desired) {
    if (input.eventVersion === input.issuedEventVersion) {
      return { stale: false, applied: true, patch: { micEnabled: true } };
    }
    if (!input.micEnabled) {
      return {
        stale: false,
        applied: false,
        patch: { micDesired: false },
      };
    }
    return { stale: false, applied: true, patch: {} };
  }

  const patch: MicLifecyclePatch = {};
  if (input.micEnabled) {
    patch.micEnabled = false;
  }
  if (input.micDesired) {
    patch.micDesired = false;
  }
  return { stale: false, applied: true, patch };
}

export interface ReconcileActualInput {
  micEnabled: boolean;
}

export function reconcileDesiredToActual(input: ReconcileActualInput): {
  micDesired: boolean;
} {
  return { micDesired: input.micEnabled };
}

export interface RejectedMicAckInput {
  sequence: number;
  currentSequence: number;
  micEnabled: boolean;
}

export function resolveRejectedMicAck(input: RejectedMicAckInput): {
  stale: boolean;
  patch: MicLifecyclePatch;
} {
  if (input.sequence !== input.currentSequence) {
    return { stale: true, patch: {} };
  }
  return {
    stale: false,
    patch: reconcileDesiredToActual({ micEnabled: input.micEnabled }),
  };
}

export interface AutoDisableInput {
  micDesired: boolean;
  eventMicEnabled: boolean;
  pendingIntentDirection: MicIntentDirection | null;
}

export function autoDisableClearsDesired(input: AutoDisableInput): boolean {
  if (!input.micDesired || input.eventMicEnabled) {
    return false;
  }
  return input.pendingIntentDirection !== "enable";
}

export function decisionReconcilesHistory(decision: InterruptionDecision): boolean {
  return decision === "silence";
}

export function interruptionAfterStateEvent(
  current: VoiceInterruptionEvent | null,
  state: VoiceState,
): VoiceInterruptionEvent | null {
  if (
    state === "idle" ||
    state === "listening" ||
    state === "capturing" ||
    state === "transcribing"
  ) {
    return null;
  }
  return current;
}

export type StatusResponseDisposition = "apply" | "stale" | "superseded";

export interface StatusResponseFenceInput {
  requestSequence: number;
  currentRequestSequence: number;
  startRevision: number;
  currentRevision: number;
}

export function statusResponseDisposition(
  input: StatusResponseFenceInput,
): StatusResponseDisposition {
  if (input.requestSequence !== input.currentRequestSequence) {
    return "superseded";
  }
  if (input.startRevision !== input.currentRevision) {
    return "stale";
  }
  return "apply";
}

export function idleVoiceDraft(version = 0): VoiceDraft {
  return {
    version,
    status: "idle",
    text: "",
    countdownMs: 0,
    autoSend: false,
    recoverable: false,
    pendingFragments: 0,
  };
}

/** Events are versioned; a payload at or below the last applied version is ignored. */
export function applyDraftEvent(lastVersion: number, draft: VoiceDraft): VoiceDraft | null {
  return draft.version > lastVersion ? draft : null;
}

/** Snapshots are authoritative, but an older snapshot never clobbers a newer event. */
export function applyDraftSnapshot(lastVersion: number, draft: VoiceDraft): VoiceDraft | null {
  return draft.version >= lastVersion ? draft : null;
}

export function hasVisibleVoiceDraft(draft: VoiceDraft): boolean {
  return draft.status !== "idle";
}

/**
 * Tracks the frozen send pause of the current draft from observed countdowns.
 * Go freezes the config per draft, so a settings edit must not rescale progress.
 * A mid-draft snapshot returns 0 (no total observed) so the UI falls back to
 * the current settings value until a full countdown reset is observed.
 */
export function nextDraftCountdownTotalMs(
  previous: VoiceDraft,
  next: VoiceDraft,
  currentTotalMs: number,
  fromSnapshot = false,
): number {
  if (next.status === "idle" || next.status === "recoverable") {
    return 0;
  }
  if (next.status !== "capturing" || next.countdownMs <= 0) {
    return currentTotalMs;
  }
  if (previous.status === "idle" || previous.status === "recoverable") {
    return fromSnapshot ? 0 : next.countdownMs;
  }
  if (fromSnapshot) {
    return currentTotalMs > 0 ? Math.max(currentTotalMs, next.countdownMs) : 0;
  }
  if (next.countdownMs > previous.countdownMs) {
    return next.countdownMs;
  }
  return currentTotalMs > 0 ? Math.max(currentTotalMs, next.countdownMs) : 0;
}

export interface VoiceStatusSuccessPatch {
  state: VoiceState;
  available: boolean;
  micEnabled: boolean;
  micDesired: boolean;
  playbackMessageId: string | null;
  draft: VoiceDraft;
  loading: false;
  statusLoaded: true;
  statusError: null;
  error: null;
}

export function statusSuccessPatch(status: VoiceStatus): VoiceStatusSuccessPatch {
  return {
    state: status.state,
    available: status.available,
    micEnabled: status.micEnabled,
    micDesired: status.micEnabled,
    playbackMessageId: status.playbackMessageId || null,
    draft: status.draft,
    loading: false,
    statusLoaded: true,
    statusError: null,
    error: null,
  };
}

export interface VoiceStatusErrorPatch {
  loading: false;
  statusLoaded: true;
  available: false;
  statusError: string;
  error: null;
}

export function statusErrorPatch(message: string): VoiceStatusErrorPatch {
  return {
    loading: false,
    statusLoaded: true,
    available: false,
    statusError: message,
    error: null,
  };
}

export interface MicLevelPatch {
  micLevel: number;
  micInputDbfs: number | null;
  micProcessed: boolean | null;
  monitorError: string | null;
}

export function normalizeMicInputDbfs(value: number | undefined): number | null {
  if (typeof value !== "number" || !Number.isFinite(value)) {
    return null;
  }
  return Math.min(MAX_MIC_SENSITIVITY_DB, Math.max(MIN_MIC_SENSITIVITY_DB, value));
}

export function micLevelEventPatch(event: VoiceMicLevelEvent): MicLevelPatch {
  if (event.error) {
    return {
      micLevel: 0,
      micInputDbfs: null,
      micProcessed: null,
      monitorError: event.error,
    };
  }
  const micLevel = Number.isFinite(event.level)
    ? Math.min(1, Math.max(0, event.level))
    : 0;
  return {
    micLevel,
    micInputDbfs: normalizeMicInputDbfs(event.inputDbfs),
    micProcessed: typeof event.processed === "boolean" ? event.processed : null,
    monitorError: null,
  };
}
