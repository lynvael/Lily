import { test } from "node:test";
import assert from "node:assert/strict";
import type { VoiceDraft, VoiceInterruptionEvent } from "../src/shared/api/backend.ts";
import {
  VOICE_INTERRUPTION_LABEL,
  VOICE_PROFILE_SWITCHING_REASON,
  deriveVoiceCountdown,
  deriveVoicePanelMode,
  type VoicePanelModeInput,
} from "../src/widgets/voice-panel/voicePanelMode.ts";

function panelInput(overrides: Partial<VoicePanelModeInput> = {}): VoicePanelModeInput {
  return {
    screen: "chat",
    microphoneEnabled: true,
    lilyVoiceEnabled: true,
    available: true,
    statusLoaded: true,
    loading: false,
    state: "idle",
    micEnabled: false,
    micDesired: false,
    pendingIntentDirection: null,
    playbackMessageId: null,
    statusError: null,
    error: null,
    playbackError: null,
    interruption: null,
    profileSwitching: false,
    ...overrides,
  };
}

const interruption: VoiceInterruptionEvent = {
  sessionId: "vs-1",
  decision: "retort",
  transcript: "hey",
};

function voiceDraft(overrides: Partial<VoiceDraft> = {}): VoiceDraft {
  return {
    version: 1,
    status: "capturing",
    text: "",
    countdownMs: 2500,
    autoSend: true,
    recoverable: false,
    pendingFragments: 0,
    ...overrides,
  };
}

test("chat idle shows only the collapsed microphone control", () => {
  const mode = deriveVoicePanelMode(panelInput());
  assert.equal(mode.visible, true);
  assert.equal(mode.layout, "collapsed");
  assert.equal(mode.plainText, false);
  assert.equal(mode.showMicControl, true);
  assert.equal(mode.micStatic, false);
  assert.equal(mode.micAction, "enable");
  assert.equal(mode.micDisabled, false);
  assert.equal(mode.micReason, null);
  assert.equal(mode.micPressed, null);
  assert.equal(mode.micLabel, "Dictate");
  assert.equal(mode.micAriaLabel, "Dictate — turn microphone on");
  assert.equal(mode.chatMicKind, "dictate");
  assert.equal(mode.showMeter, false);
  assert.equal(mode.showRecordingIndicator, false);
  assert.equal(mode.showStatusRegion, false);
  assert.equal(mode.statusLabel, null);
  assert.equal(mode.showStopPlayback, false);
});

test("microphone permission off hides mic controls and meter; both off is plain text", () => {
  const noMic = deriveVoicePanelMode(panelInput({ microphoneEnabled: false }));
  assert.equal(noMic.visible, false);
  assert.equal(noMic.layout, "hidden");
  assert.equal(noMic.showMicControl, false);
  assert.equal(noMic.showMeter, false);
  assert.equal(noMic.showRecordingIndicator, false);
  assert.equal(noMic.chatMicKind, "none");
  assert.equal(noMic.micAction, "none");
  assert.equal(noMic.micLabel, null);
  assert.equal(noMic.micAriaLabel, null);
  assert.equal(noMic.plainText, false);

  const bothOff = deriveVoicePanelMode(
    panelInput({ microphoneEnabled: false, lilyVoiceEnabled: false }),
  );
  assert.equal(bothOff.visible, false);
  assert.equal(bothOff.showMicControl, false);
  assert.equal(bothOff.showMeter, false);
  assert.equal(bothOff.plainText, true);
});

test("microphone permission off keeps active playback stoppable", () => {
  const mode = deriveVoicePanelMode(
    panelInput({
      microphoneEnabled: false,
      state: "speaking",
      playbackMessageId: "msg-1",
    }),
  );
  assert.equal(mode.visible, true);
  assert.equal(mode.layout, "expanded");
  assert.equal(mode.showMicControl, false);
  assert.equal(mode.showMeter, false);
  assert.equal(mode.showRecordingIndicator, false);
  assert.equal(mode.showStopPlayback, true);
  assert.equal(mode.statusLabel, "Speaking…");
});

test("unavailable voice keeps a disabled factual mic control when permitted", () => {
  const unavailable = deriveVoicePanelMode(
    panelInput({ available: false, statusLoaded: true }),
  );
  assert.equal(unavailable.visible, true);
  assert.equal(unavailable.layout, "collapsed");
  assert.equal(unavailable.showMicControl, true);
  assert.equal(unavailable.micAction, "none");
  assert.equal(unavailable.micDisabled, true);
  assert.equal(unavailable.micReason, "Microphone capture is unavailable");
  assert.equal(unavailable.micLabel, "Dictate");
  assert.equal(unavailable.micAriaLabel, "Dictate — turn microphone on");
  assert.equal(unavailable.chatMicKind, "dictate");

  const statusError = deriveVoicePanelMode(
    panelInput({
      available: false,
      statusLoaded: true,
      statusError: "status down",
    }),
  );
  assert.equal(statusError.layout, "expanded");
  assert.equal(statusError.showStatusError, true);
  assert.equal(statusError.micReason, "Microphone status is unavailable");
  assert.equal(statusError.micAction, "none");

  const loadingStatus = deriveVoicePanelMode(
    panelInput({ available: false, statusLoaded: false, loading: true }),
  );
  assert.equal(loadingStatus.visible, true);
  assert.equal(loadingStatus.layout, "collapsed");
  assert.equal(loadingStatus.micReason, "Loading microphone status…");
});

test("unavailable capture keeps playback identity and Stop playback available", () => {
  const playing = deriveVoicePanelMode(
    panelInput({
      available: false,
      statusLoaded: true,
      state: "speaking",
      playbackMessageId: "msg-1",
      statusError: "voice pipeline unavailable",
    }),
  );
  assert.equal(playing.visible, true);
  assert.equal(playing.layout, "expanded");
  assert.equal(playing.showStopPlayback, true);
  assert.equal(playing.showStatusError, true);
  assert.equal(playing.showMicControl, true);
  assert.equal(playing.micAction, "none");
  assert.equal(playing.micDisabled, true);
  assert.equal(playing.micReason, "Microphone status is unavailable");
  assert.equal(/TTS|text to speech|speech/i.test(playing.micReason ?? ""), false);

  const settingsPlaying = deriveVoicePanelMode(
    panelInput({
      screen: "settings",
      available: false,
      statusLoaded: true,
      state: "speaking",
      playbackMessageId: "msg-1",
    }),
  );
  assert.equal(settingsPlaying.visible, true);
  assert.equal(settingsPlaying.layout, "expanded");
  assert.equal(settingsPlaying.showStopPlayback, true);
  assert.equal(settingsPlaying.micReason, null);

  const idleUnavailable = deriveVoicePanelMode(
    panelInput({ available: false, statusLoaded: true }),
  );
  assert.equal(idleUnavailable.micReason, "Microphone capture is unavailable");
  assert.equal(/TTS|text to speech|speech/i.test(idleUnavailable.micReason ?? ""), false);
});

test("connecting expands the chat panel and stays cancellable", () => {
  const mode = deriveVoicePanelMode(
    panelInput({
      micDesired: true,
      micEnabled: false,
      pendingIntentDirection: "enable",
    }),
  );
  assert.equal(mode.layout, "expanded");
  assert.equal(mode.micConfirmedOn, false);
  assert.equal(mode.micConnecting, true);
  assert.equal(mode.micAction, "disable");
  assert.equal(mode.micDisabled, false);
  assert.equal(mode.micLabel, null);
  assert.equal(mode.micAriaLabel, "Cancel microphone connection");
  assert.equal(mode.chatMicKind, "connecting");
  assert.equal(mode.statusLabel, "Connecting microphone…");
  assert.equal(mode.showMeter, false);
  assert.equal(mode.showRecordingIndicator, false);
  assert.equal(mode.showStatusRegion, true);
});

test("cancelling a pending connection shows a distinct disabled transient state", () => {
  const chatCancelling = deriveVoicePanelMode(
    panelInput({
      micDesired: false,
      micEnabled: false,
      pendingIntentDirection: "disable",
    }),
  );
  assert.equal(chatCancelling.layout, "expanded");
  assert.equal(chatCancelling.micConnecting, false);
  assert.equal(chatCancelling.micCancelling, true);
  assert.equal(chatCancelling.micAction, "none");
  assert.equal(chatCancelling.micDisabled, true);
  assert.equal(chatCancelling.micStatic, false);
  assert.equal(chatCancelling.micLabel, null);
  assert.notEqual(chatCancelling.micLabel, "Mic off");
  assert.equal(chatCancelling.micAriaLabel, "Cancelling microphone connection…");
  assert.equal(chatCancelling.chatMicKind, "cancelling");
  assert.equal(chatCancelling.statusLabel, "Cancelling microphone connection…");
  assert.equal(chatCancelling.showStatusRegion, true);
  assert.equal(chatCancelling.showMeter, false);
  assert.equal(chatCancelling.showRecordingIndicator, false);

  const settingsCancelling = deriveVoicePanelMode(
    panelInput({
      screen: "settings",
      micDesired: false,
      micEnabled: false,
      pendingIntentDirection: "disable",
    }),
  );
  assert.equal(settingsCancelling.layout, "expanded");
  assert.equal(settingsCancelling.showMicControl, true);
  assert.equal(settingsCancelling.micStatic, false);
  assert.equal(settingsCancelling.micCancelling, true);
  assert.equal(settingsCancelling.micAction, "none");
  assert.equal(settingsCancelling.micDisabled, true);
  assert.equal(settingsCancelling.micLabel, null);
  assert.equal(settingsCancelling.statusLabel, "Cancelling microphone connection…");

  const settledChat = deriveVoicePanelMode(panelInput());
  assert.equal(settledChat.layout, "collapsed");
  assert.equal(settledChat.micCancelling, false);
  assert.equal(settledChat.micLabel, "Dictate");
  assert.equal(settledChat.micAction, "enable");

  const settledSettings = deriveVoicePanelMode(
    panelInput({ screen: "settings" }),
  );
  assert.equal(settledSettings.layout, "hidden");
  assert.equal(settledSettings.visible, false);
});

test("confirmed microphone shows on state and meter; disabling retains Mic on until confirmed", () => {
  const on = deriveVoicePanelMode(
    panelInput({
      state: "listening",
      micEnabled: true,
      micDesired: true,
      pendingIntentDirection: null,
    }),
  );
  assert.equal(on.layout, "expanded");
  assert.equal(on.micConfirmedOn, true);
  assert.equal(on.micAction, "disable");
  assert.equal(on.micLabel, "Stop");
  assert.equal(on.micAriaLabel, "Stop — turn microphone off");
  assert.equal(on.chatMicKind, "recording");
  assert.equal(on.showMeter, true);
  assert.equal(on.showRecordingIndicator, true);
  assert.equal(on.statusLabel, "Listening…");

  const stopping = deriveVoicePanelMode(
    panelInput({
      state: "listening",
      micEnabled: true,
      micDesired: false,
      pendingIntentDirection: "disable",
    }),
  );
  assert.equal(stopping.micConfirmedOn, true);
  assert.equal(stopping.micStopping, true);
  assert.equal(stopping.micAction, "none");
  assert.equal(stopping.micDisabled, true);
  assert.equal(stopping.micLabel, "Stop");
  assert.notEqual(stopping.micLabel, "Dictate");
  assert.equal(stopping.micAriaLabel, "Stop — turn microphone off");
  assert.equal(stopping.chatMicKind, "stopping");
  assert.equal(stopping.showMeter, true);
  assert.equal(stopping.showRecordingIndicator, true);
});

test("stop playback is visible only while a playback message id is present", () => {
  assert.equal(
    deriveVoicePanelMode(panelInput({ playbackMessageId: null })).showStopPlayback,
    false,
  );
  assert.equal(
    deriveVoicePanelMode(panelInput({ playbackMessageId: "" })).showStopPlayback,
    false,
  );
  const speaking = deriveVoicePanelMode(
    panelInput({ state: "speaking", playbackMessageId: "msg-9" }),
  );
  assert.equal(speaking.showStopPlayback, true);
  assert.equal(speaking.statusLabel, "Speaking…");
});

test("chat action pill is not a toggle while settings mic keeps toggle semantics", () => {
  const chat = deriveVoicePanelMode(
    panelInput({ state: "listening", micEnabled: true, micDesired: true }),
  );
  assert.equal(chat.micPressed, null);
  assert.equal(chat.chatMicKind, "recording");

  const settingsOn = deriveVoicePanelMode(
    panelInput({
      screen: "settings",
      state: "listening",
      micEnabled: true,
      micDesired: true,
    }),
  );
  assert.equal(settingsOn.micPressed, true);

  const settingsStaticOff = deriveVoicePanelMode(
    panelInput({ screen: "settings", state: "speaking" }),
  );
  assert.equal(settingsStaticOff.micPressed, false);
});

test("settings panel appears only for active sessions, connecting or attention", () => {
  const idle = deriveVoicePanelMode(panelInput({ screen: "settings" }));
  assert.equal(idle.visible, false);
  assert.equal(idle.layout, "hidden");

  const speaking = deriveVoicePanelMode(
    panelInput({ screen: "settings", state: "speaking" }),
  );
  assert.equal(speaking.visible, true);
  assert.equal(speaking.layout, "expanded");
  assert.equal(speaking.showMicControl, true);
  assert.equal(speaking.micStatic, true);
  assert.equal(speaking.micAction, "none");
  assert.equal(speaking.micDisabled, true);
  assert.equal(speaking.micPressed, false);
  assert.equal(speaking.micLabel, "Mic off");
  assert.equal(speaking.statusLabel, "Speaking…");
  assert.equal(speaking.showMeter, false);

  const connecting = deriveVoicePanelMode(
    panelInput({
      screen: "settings",
      micDesired: true,
      micEnabled: false,
      pendingIntentDirection: "enable",
    }),
  );
  assert.equal(connecting.layout, "expanded");
  assert.equal(connecting.micStatic, false);
  assert.equal(connecting.micAction, "disable");
  assert.equal(connecting.micLabel, null);
  assert.equal(connecting.statusLabel, "Connecting microphone…");

  const active = deriveVoicePanelMode(
    panelInput({
      screen: "settings",
      state: "listening",
      micEnabled: true,
      micDesired: true,
    }),
  );
  assert.equal(active.layout, "expanded");
  assert.equal(active.micStatic, false);
  assert.equal(active.micAction, "disable");
  assert.equal(active.micConfirmedOn, true);
  assert.equal(active.showMeter, true);

  const playbackOnly = deriveVoicePanelMode(
    panelInput({
      screen: "settings",
      playbackMessageId: "msg-1",
      state: "speaking",
    }),
  );
  assert.equal(playbackOnly.visible, true);
  assert.equal(playbackOnly.showStopPlayback, true);
  assert.equal(playbackOnly.micStatic, true);

  const runtimeError = deriveVoicePanelMode(
    panelInput({ screen: "settings", error: "runtime failed" }),
  );
  assert.equal(runtimeError.visible, true);
  assert.equal(runtimeError.showRuntimeError, true);
});

test("settings panel hides mic control and meter when microphone permission is off", () => {
  const mode = deriveVoicePanelMode(
    panelInput({
      screen: "settings",
      microphoneEnabled: false,
      state: "speaking",
      playbackMessageId: "msg-1",
    }),
  );
  assert.equal(mode.visible, true);
  assert.equal(mode.layout, "expanded");
  assert.equal(mode.showMicControl, false);
  assert.equal(mode.showMeter, false);
  assert.equal(mode.micAction, "none");
  assert.equal(mode.showStopPlayback, true);

  const bothOff = deriveVoicePanelMode(
    panelInput({
      screen: "settings",
      microphoneEnabled: false,
      lilyVoiceEnabled: false,
    }),
  );
  assert.equal(bothOff.visible, false);
  assert.equal(bothOff.plainText, true);
});

test("expanded panel surfaces interruption and all applicable error flags", () => {
  const mode = deriveVoicePanelMode(
    panelInput({
      state: "thinking",
      interruption,
      statusError: "status failed",
      error: "runtime failed",
      playbackError: "stop failed",
    }),
  );
  assert.equal(mode.layout, "expanded");
  assert.equal(mode.showInterruption, true);
  assert.equal(mode.showStatusError, true);
  assert.equal(mode.showRuntimeError, true);
  assert.equal(mode.showPlaybackError, true);
  assert.equal(mode.statusLabel, "Thinking…");
});

test("interruption labels cover every decision including silence", () => {
  assert.deepEqual(VOICE_INTERRUPTION_LABEL, {
    yield: "Lily stopped",
    continue: "Lily continued",
    retort: "Lily retorted",
    silence: "Lily stayed silent",
  });
  const mode = deriveVoicePanelMode(
    panelInput({
      state: "thinking",
      interruption: { sessionId: "vs-1", decision: "silence", transcript: "hmm" },
    }),
  );
  assert.equal(mode.showInterruption, true);
});

test("countdown shows remaining time and progress while auto-send is armed", () => {
  const view = deriveVoiceCountdown(voiceDraft({ countdownMs: 1250 }), 2500);
  assert.equal(view.visible, true);
  assert.equal(view.kind, "countdown");
  assert.equal(view.label, "1.3 s");
  assert.equal(view.accessibleLabel, "Auto-send in 1.3 seconds");
  assert.equal(view.progressPercent, 50);

  const full = deriveVoiceCountdown(voiceDraft({ countdownMs: 2500 }), 2500);
  assert.equal(full.progressPercent, 100);

  const clamped = deriveVoiceCountdown(voiceDraft({ countdownMs: 9999 }), 2500);
  assert.equal(clamped.progressPercent, 100);
  assert.equal(clamped.label, "2.5 s");

  const resumedSpeech = deriveVoiceCountdown(voiceDraft({ countdownMs: 2500 }), 2500);
  assert.equal(resumedSpeech.progressPercent, 100);
});

test("countdown hides when idle, not armed or elapsed, and shows pending STT after elapsed", () => {
  assert.equal(deriveVoiceCountdown(voiceDraft({ status: "idle" }), 2500).visible, false);
  assert.equal(deriveVoiceCountdown(voiceDraft({ autoSend: false }), 2500).visible, false);
  assert.equal(deriveVoiceCountdown(voiceDraft({ countdownMs: 0 }), 2500).visible, false);
  assert.equal(
    deriveVoiceCountdown(
      voiceDraft({ status: "recoverable", recoverable: true, autoSend: false }),
      2500,
    ).visible,
    false,
  );

  const pending = deriveVoiceCountdown(
    voiceDraft({ status: "transcribing", countdownMs: 0, pendingFragments: 1 }),
    2500,
  );
  assert.equal(pending.visible, true);
  assert.equal(pending.kind, "pending");
  assert.equal(pending.label, "Waiting for transcription…");
  assert.equal(pending.accessibleLabel, "Waiting for transcription…");

  const decision = deriveVoiceCountdown(
    voiceDraft({ status: "transcribing", countdownMs: 0, pendingFragments: 0 }),
    2500,
  );
  assert.equal(decision.visible, true);
  assert.equal(decision.kind, "decision");
  assert.equal(decision.label, "Deciding how to respond…");
  assert.equal(decision.accessibleLabel, "Deciding how to respond…");
});

test("profile switching gates new chat capture but keeps active capture, stops and settings usable", () => {
  const idle = deriveVoicePanelMode(panelInput({ profileSwitching: true }));
  assert.equal(idle.micAction, "none");
  assert.equal(idle.micDisabled, true);
  assert.equal(idle.micReason, VOICE_PROFILE_SWITCHING_REASON);
  assert.equal(idle.micLabel, "Dictate");
  assert.equal(idle.chatMicKind, "dictate");

  const active = deriveVoicePanelMode(
    panelInput({
      state: "listening",
      micEnabled: true,
      micDesired: true,
      profileSwitching: true,
    }),
  );
  assert.equal(active.micAction, "disable");
  assert.equal(active.micDisabled, false);
  assert.equal(active.chatMicKind, "recording");
  assert.equal(active.showRecordingIndicator, true);
  assert.equal(active.micLabel, "Stop");

  const connecting = deriveVoicePanelMode(
    panelInput({
      micDesired: true,
      micEnabled: false,
      pendingIntentDirection: "enable",
      profileSwitching: true,
    }),
  );
  assert.equal(connecting.micAction, "disable");
  assert.equal(connecting.micDisabled, false);
  assert.equal(connecting.chatMicKind, "connecting");

  const settingsActive = deriveVoicePanelMode(
    panelInput({
      screen: "settings",
      state: "listening",
      micEnabled: true,
      micDesired: true,
      profileSwitching: true,
    }),
  );
  assert.equal(settingsActive.micAction, "disable");
  assert.equal(settingsActive.micDisabled, false);
  assert.equal(settingsActive.micLabel, "Mic on");
});
