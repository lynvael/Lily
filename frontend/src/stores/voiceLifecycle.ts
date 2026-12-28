import type { VoiceInterruptionEvent, VoiceState, VoiceStatus } from "../lib/backend";

export type MicIntentDirection = "enable" | "disable";

export function intentDirection(desired: boolean): MicIntentDirection {
  return desired ? "enable" : "disable";
}

export interface MicLifecyclePatch {
  micEnabled?: boolean;
  micDesired?: boolean;
  conversationId?: string | null;
  desiredConversationId?: string | null;
}

export interface AppliedMicAckInput {
  sequence: number;
  currentSequence: number;
  desired: boolean;
  target: string;
  issuedEventVersion: number;
  eventVersion: number;
  micEnabled: boolean;
  conversationId: string | null;
  micDesired: boolean;
  desiredConversationId: string | null;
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
      return {
        stale: false,
        applied: true,
        patch: { micEnabled: true, conversationId: input.target },
      };
    }
    if (!input.micEnabled) {
      return {
        stale: false,
        applied: false,
        patch: { micDesired: false, desiredConversationId: null },
      };
    }
    if (
      input.conversationId !== null &&
      input.conversationId !== "" &&
      input.conversationId !== input.target
    ) {
      return {
        stale: false,
        applied: false,
        patch: {
          micDesired: true,
          desiredConversationId: input.conversationId,
        },
      };
    }
    return {
      stale: false,
      applied: true,
      patch: input.conversationId ? {} : { conversationId: input.target },
    };
  }

  const patch: MicLifecyclePatch = {};
  if (input.micEnabled) {
    patch.micEnabled = false;
  }
  if (input.micDesired) {
    patch.micDesired = false;
  }
  if (input.desiredConversationId !== null) {
    patch.desiredConversationId = null;
  }
  return { stale: false, applied: true, patch };
}

export interface ReconcileActualInput {
  micEnabled: boolean;
  conversationId: string | null;
}

export function reconcileDesiredToActual(input: ReconcileActualInput): {
  micDesired: boolean;
  desiredConversationId: string | null;
} {
  if (input.micEnabled && input.conversationId) {
    return {
      micDesired: true,
      desiredConversationId: input.conversationId,
    };
  }
  return { micDesired: false, desiredConversationId: null };
}

export interface RejectedMicAckInput {
  sequence: number;
  currentSequence: number;
  micEnabled: boolean;
  conversationId: string | null;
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
    patch: reconcileDesiredToActual({
      micEnabled: input.micEnabled,
      conversationId: input.conversationId,
    }),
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

export interface VoiceStatusSuccessPatch {
  state: VoiceState;
  available: boolean;
  micEnabled: boolean;
  micDesired: boolean;
  conversationId: string | null;
  desiredConversationId: string | null;
  playbackMessageId: string | null;
  loading: false;
  statusLoaded: true;
  statusError: null;
  error: null;
}

export function statusSuccessPatch(status: VoiceStatus): VoiceStatusSuccessPatch {
  const conversationId = status.conversationId || null;
  return {
    state: status.state,
    available: status.available,
    micEnabled: status.micEnabled,
    micDesired: status.micEnabled,
    conversationId,
    desiredConversationId: status.micEnabled ? conversationId : null,
    playbackMessageId: status.playbackMessageId || null,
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
