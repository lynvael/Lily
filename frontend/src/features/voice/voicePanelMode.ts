import type {
  InterruptionDecision,
  VoiceInterruptionEvent,
  VoiceState,
} from "../../lib/backend";
import type { MicIntentDirection } from "../../stores/voiceLifecycle";

export const VOICE_STATE_LABEL: Record<VoiceState, string> = {
  idle: "Voice idle",
  listening: "Listening…",
  capturing: "Capturing speech…",
  transcribing: "Transcribing…",
  arbitrating: "Deciding how to respond…",
  thinking: "Thinking…",
  speaking: "Speaking…",
};

export const VOICE_INTERRUPTION_LABEL: Record<InterruptionDecision, string> = {
  yield: "Lily stopped",
  continue: "Lily continued",
  retort: "Lily retorted",
};

export type VoicePanelScreen = "chat" | "settings";

export type VoicePanelLayout = "hidden" | "collapsed" | "expanded";

export type VoicePanelMicAction = "enable" | "disable" | "none";

export type ChatMicKind =
  | "none"
  | "dictate"
  | "recording"
  | "stopping"
  | "connecting"
  | "cancelling";

export const VOICE_CONNECTING_LABEL = "Connecting microphone…";
export const VOICE_CANCELLING_CONNECTION_LABEL = "Cancelling microphone connection…";
export const VOICE_PROFILE_SWITCHING_REASON = "Applying the selected LLM profile…";

export interface VoicePanelModeInput {
  screen: VoicePanelScreen;
  microphoneEnabled: boolean;
  lilyVoiceEnabled: boolean;
  available: boolean;
  statusLoaded: boolean;
  loading: boolean;
  state: VoiceState;
  micEnabled: boolean;
  micDesired: boolean;
  pendingIntentDirection: MicIntentDirection | null;
  playbackMessageId: string | null;
  statusError: string | null;
  error: string | null;
  playbackError: string | null;
  interruption: VoiceInterruptionEvent | null;
  activeConversationId: string | null;
  activeLocked: boolean;
  profileSwitching: boolean;
}

export interface VoicePanelMode {
  visible: boolean;
  layout: VoicePanelLayout;
  plainText: boolean;
  showMicControl: boolean;
  micStatic: boolean;
  micAction: VoicePanelMicAction;
  micDisabled: boolean;
  micReason: string | null;
  micConfirmedOn: boolean;
  micPressed: boolean | null;
  micConnecting: boolean;
  micCancelling: boolean;
  micStopping: boolean;
  micLabel: string | null;
  micAriaLabel: string | null;
  chatMicKind: ChatMicKind;
  showMeter: boolean;
  showRecordingIndicator: boolean;
  showStatusRegion: boolean;
  statusLabel: string | null;
  showInterruption: boolean;
  showStopPlayback: boolean;
  showStatusError: boolean;
  showRuntimeError: boolean;
  showPlaybackError: boolean;
}

export function deriveVoicePanelMode(input: VoicePanelModeInput): VoicePanelMode {
  const connecting = input.micDesired && !input.micEnabled;
  const pendingEnable = input.pendingIntentDirection === "enable";
  const pendingDisable = input.pendingIntentDirection === "disable";
  const cancelling = pendingDisable && !input.micDesired && !input.micEnabled;
  const stopping =
    input.micEnabled &&
    (!input.micDesired || input.pendingIntentDirection === "disable");
  const hasPlayback = Boolean(input.playbackMessageId);
  const hasErrors =
    input.statusError !== null ||
    input.error !== null ||
    input.playbackError !== null;
  const expanded =
    input.state !== "idle" ||
    input.micEnabled ||
    connecting ||
    pendingEnable ||
    pendingDisable ||
    hasPlayback ||
    hasErrors ||
    input.interruption !== null;

  let layout: VoicePanelLayout;
  if (input.screen === "settings") {
    layout = expanded ? "expanded" : "hidden";
  } else if (expanded) {
    layout = "expanded";
  } else if (input.microphoneEnabled) {
    layout = "collapsed";
  } else {
    layout = "hidden";
  }

  const visible = layout !== "hidden";
  const plainText = !input.microphoneEnabled && !input.lilyVoiceEnabled;

  const canEnable =
    input.microphoneEnabled &&
    input.available &&
    input.activeConversationId !== null &&
    !input.activeLocked &&
    !(input.screen === "chat" && input.profileSwitching);

  const showMicControl =
    input.microphoneEnabled &&
    layout !== "hidden" &&
    (input.screen === "chat" || layout === "expanded");
  const micStatic =
    input.screen === "settings" &&
    showMicControl &&
    !input.micEnabled &&
    !input.micDesired &&
    !cancelling;

  let micAction: VoicePanelMicAction = "none";
  if (showMicControl && !micStatic && !pendingDisable && !stopping) {
    if (connecting) {
      micAction = "disable";
    } else if (input.micEnabled && input.micDesired) {
      micAction = "disable";
    } else if (!input.micEnabled && !input.micDesired && canEnable) {
      micAction = "enable";
    }
  }

  let micReason: string | null = null;
  if (
    input.screen === "chat" &&
    showMicControl &&
    !input.micEnabled &&
    !input.micDesired &&
    !pendingDisable &&
    micAction !== "enable"
  ) {
    if (!input.available) {
      micReason = !input.statusLoaded
        ? "Loading voice status…"
        : input.statusError !== null
          ? "Voice is unavailable"
          : "Voice is unavailable in this build";
    } else if (input.activeConversationId === null) {
      micReason = "Select or create a conversation first";
    } else if (input.activeLocked) {
      micReason = "This conversation is being deleted";
    } else if (input.profileSwitching) {
      micReason = VOICE_PROFILE_SWITCHING_REASON;
    }
  }

  let micLabel: string | null;
  if (!showMicControl) {
    micLabel = null;
  } else if (input.screen === "settings") {
    micLabel = input.micEnabled
      ? "Mic on"
      : input.micDesired || cancelling
        ? null
        : "Mic off";
  } else if (cancelling || connecting) {
    micLabel = null;
  } else if (input.micEnabled) {
    micLabel = "Stop";
  } else {
    micLabel = "Dictate";
  }

  let chatMicKind: ChatMicKind = "none";
  if (input.screen === "chat" && showMicControl) {
    if (cancelling) {
      chatMicKind = "cancelling";
    } else if (connecting) {
      chatMicKind = "connecting";
    } else if (input.micEnabled) {
      chatMicKind = stopping ? "stopping" : "recording";
    } else {
      chatMicKind = "dictate";
    }
  }

  let micAriaLabel: string | null = null;
  if (showMicControl) {
    if (input.screen === "settings") {
      micAriaLabel = micStatic
        ? "Mic off"
        : cancelling
          ? VOICE_CANCELLING_CONNECTION_LABEL
          : connecting
            ? "Cancel microphone connection"
            : micAction === "enable" || (!input.micEnabled && !stopping)
              ? "Turn microphone on"
              : "Turn microphone off";
    } else if (cancelling) {
      micAriaLabel = VOICE_CANCELLING_CONNECTION_LABEL;
    } else if (connecting) {
      micAriaLabel = "Cancel microphone connection";
    } else if (input.micEnabled) {
      micAriaLabel = "Stop — turn microphone off";
    } else {
      micAriaLabel = "Dictate — turn microphone on";
    }
  }

  const micConfirmedOn = input.micEnabled;
  const showMeter =
    input.microphoneEnabled && input.micEnabled && layout === "expanded";

  return {
    visible,
    layout,
    plainText,
    showMicControl,
    micStatic,
    micAction,
    micDisabled: showMicControl && (micStatic || micAction === "none"),
    micReason,
    micConfirmedOn,
    micPressed: input.screen === "settings" ? micConfirmedOn : null,
    micConnecting: connecting,
    micCancelling: cancelling,
    micStopping: stopping,
    micLabel,
    micAriaLabel,
    chatMicKind,
    showMeter,
    showRecordingIndicator: input.screen === "chat" && showMeter,
    showStatusRegion: layout === "expanded",
    statusLabel: connecting
      ? VOICE_CONNECTING_LABEL
      : cancelling
        ? VOICE_CANCELLING_CONNECTION_LABEL
        : input.state !== "idle"
          ? VOICE_STATE_LABEL[input.state]
          : null,
    showInterruption: layout === "expanded" && input.interruption !== null,
    showStopPlayback: hasPlayback,
    showStatusError: input.statusError !== null,
    showRuntimeError: input.error !== null,
    showPlaybackError: input.playbackError !== null,
  };
}
