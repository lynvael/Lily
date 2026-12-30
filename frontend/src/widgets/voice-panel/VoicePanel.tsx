import { useEffect, useId, useRef, type ReactNode } from "react";
import {
  AudioLines,
  Brain,
  Captions,
  Circle,
  Ear,
  LoaderCircle,
  Mic,
  MicOff,
  Scale,
  Square,
  Volume2,
  type LucideIcon,
} from "lucide-react";
import { cn } from "cn";
import { ErrorNotice } from "../../shared/ui/ErrorNotice";
import { Button } from "../../shared/ui/button";
import type { VoiceState } from "../../shared/api/backend";
import {
  DEFAULT_LILY_VOICE_ENABLED,
  DEFAULT_MICROPHONE_ENABLED,
  DEFAULT_SEND_SILENCE_MS,
} from "../../shared/api/defaults";
import { useSettingsStore } from "../../entities/settings";
import { useVoiceStore } from "../../entities/voice";
import { VoiceDashedLevelMeter } from "./VoiceDashedLevelMeter";
import { VoiceLevelMeter } from "./VoiceLevelMeter";
import {
  VOICE_CANCELLING_CONNECTION_LABEL,
  VOICE_INTERRUPTION_LABEL,
  deriveVoiceCountdown,
  deriveVoicePanelMode,
  type VoiceCountdownView,
  type VoicePanelScreen,
} from "./voicePanelMode";

const STATE_ICON: Record<VoiceState, LucideIcon> = {
  idle: Circle,
  listening: Ear,
  capturing: AudioLines,
  transcribing: Captions,
  arbitrating: Scale,
  thinking: Brain,
  speaking: Volume2,
};

function VoiceDictationCountdown({ view }: { view: VoiceCountdownView }) {
  if (!view.visible) {
    return null;
  }
  if (view.kind !== "countdown") {
    return (
      <span
        role="timer"
        aria-live="off"
        aria-label={view.accessibleLabel}
        className="text-xs whitespace-nowrap text-muted-foreground"
      >
        {view.label}
      </span>
    );
  }
  return (
    <span
      role="timer"
      aria-live="off"
      aria-label={view.accessibleLabel}
      className="inline-flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground"
    >
      <span
        aria-hidden="true"
        className="h-1 w-10 overflow-hidden rounded-full bg-muted"
      >
        <span
          className="block h-full rounded-full bg-primary transition-[width] duration-100 motion-reduce:transition-none"
          style={{ width: `${view.progressPercent}%` }}
        />
      </span>
      <span aria-hidden="true" className="tabular-nums">
        {view.label}
      </span>
    </span>
  );
}

export function VoicePanel({ screen }: { screen: VoicePanelScreen }) {
  const state = useVoiceStore((store) => store.state);
  const available = useVoiceStore((store) => store.available);
  const statusLoaded = useVoiceStore((store) => store.statusLoaded);
  const loading = useVoiceStore((store) => store.loading);
  const micEnabled = useVoiceStore((store) => store.micEnabled);
  const micDesired = useVoiceStore((store) => store.micDesired);
  const pendingIntentDirection = useVoiceStore((store) => store.pendingIntentDirection);
  const playbackMessageId = useVoiceStore((store) => store.playbackMessageId);
  const statusError = useVoiceStore((store) => store.statusError);
  const error = useVoiceStore((store) => store.error);
  const playbackError = useVoiceStore((store) => store.playbackError);
  const interruption = useVoiceStore((store) => store.interruption);
  const draft = useVoiceStore((store) => store.draft);
  const draftCountdownTotalMs = useVoiceStore((store) => store.draftCountdownTotalMs);
  const enableMic = useVoiceStore((store) => store.enableMic);
  const disableMic = useVoiceStore((store) => store.disableMic);
  const loadStatus = useVoiceStore((store) => store.loadStatus);
  const stopPlayback = useVoiceStore((store) => store.stopPlayback);
  const dismissError = useVoiceStore((store) => store.dismissError);
  const dismissPlaybackError = useVoiceStore((store) => store.dismissPlaybackError);

  const microphoneEnabled = useSettingsStore(
    (store) => store.settings?.microphoneEnabled ?? DEFAULT_MICROPHONE_ENABLED,
  );
  const lilyVoiceEnabled = useSettingsStore(
    (store) => store.settings?.lilyVoiceEnabled ?? DEFAULT_LILY_VOICE_ENABLED,
  );
  const profileSwitching = useSettingsStore((store) => store.profileSwitch.pending);
  const sendSilenceMs = useSettingsStore(
    (store) => store.settings?.sendSilenceMs ?? DEFAULT_SEND_SILENCE_MS,
  );

  const chatRootRef = useRef<HTMLDivElement>(null);
  const settingsRootRef = useRef<HTMLElement>(null);
  const micButtonRef = useRef<HTMLButtonElement>(null);
  const wasStopVisibleRef = useRef(false);
  const micReasonId = useId();

  const countdown = deriveVoiceCountdown(
    draft,
    draftCountdownTotalMs > 0 ? draftCountdownTotalMs : sendSilenceMs,
  );

  const mode = deriveVoicePanelMode({
    screen,
    microphoneEnabled,
    lilyVoiceEnabled,
    available,
    statusLoaded,
    loading,
    state,
    micEnabled,
    micDesired,
    pendingIntentDirection,
    playbackMessageId,
    statusError,
    error,
    playbackError,
    interruption,
    profileSwitching,
  });

  useEffect(() => {
    const wasVisible = wasStopVisibleRef.current;
    wasStopVisibleRef.current = mode.showStopPlayback;
    if (!wasVisible || mode.showStopPlayback) {
      return;
    }
    const active = document.activeElement;
    if (active !== null && active !== document.body) {
      return;
    }
    const micButton = micButtonRef.current;
    if (micButton && micButton.getAttribute("aria-disabled") !== "true") {
      micButton.focus();
      return;
    }
    const root = screen === "chat" ? chatRootRef.current : settingsRootRef.current;
    if (root) {
      root.focus();
      return;
    }
    const fallback =
      document.getElementById("chat-composer") ?? document.getElementById("settings-content");
    if (fallback instanceof HTMLElement) {
      fallback.focus();
    }
  }, [mode.showStopPlayback, screen]);

  if (!mode.visible) {
    return null;
  }

  const onMicClick = (): void => {
    if (mode.micDisabled) {
      return;
    }
    if (mode.micAction === "disable") {
      void disableMic();
    } else if (mode.micAction === "enable") {
      void enableMic();
    }
  };

  const onStopPlayback = (): void => {
    if (playbackMessageId) {
      void stopPlayback(playbackMessageId);
    }
  };

  const micReasonNode =
    mode.micReason !== null ? (
      <span id={micReasonId} className="sr-only">
        {mode.micReason}
      </span>
    ) : null;

  const errorNotices = (
    <>
      {mode.showStatusError && statusError !== null && (
        <ErrorNotice
          operation="voice.status"
          diagnostic={statusError}
          onRetry={() => void loadStatus()}
          retrying={loading}
        />
      )}
      {mode.showRuntimeError && error !== null && (
        <ErrorNotice
          operation="voice.runtime"
          diagnostic={error}
          onDismiss={dismissError}
        />
      )}
      {mode.showPlaybackError && playbackError !== null && (
        <ErrorNotice
          operation="voice.stopPlayback"
          diagnostic={playbackError}
          onDismiss={dismissPlaybackError}
        />
      )}
    </>
  );

  const hasErrors =
    mode.showStatusError || mode.showRuntimeError || mode.showPlaybackError;

  if (screen === "chat") {
    const spinnerStatus = mode.micConnecting || mode.micCancelling;
    const StatusIcon = spinnerStatus ? LoaderCircle : STATE_ICON[state];
    const showStatus =
      mode.showStatusRegion &&
      (mode.statusLabel !== null || (mode.showInterruption && interruption !== null));
    const hasControls =
      mode.showMicControl ||
      mode.showRecordingIndicator ||
      mode.showStopPlayback ||
      showStatus;

    if (!hasControls && !hasErrors) {
      return null;
    }

    const chatMicTitle = mode.micStopping
      ? "Stopping…"
      : mode.micCancelling
        ? VOICE_CANCELLING_CONNECTION_LABEL
        : (mode.micReason ?? mode.micAriaLabel ?? undefined);

    return (
      <>
        {hasControls && (
          <div
            ref={chatRootRef}
            tabIndex={-1}
            className="order-1 flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-2 outline-none"
          >
            {mode.showMicControl && (
              <Button
                ref={micButtonRef}
                type="button"
                variant="outline"
                size={mode.micLabel !== null ? "default" : "icon"}
                onClick={onMicClick}
                aria-disabled={mode.micDisabled || undefined}
                aria-label={mode.micAriaLabel ?? undefined}
                aria-describedby={mode.micReason ? micReasonId : undefined}
                title={chatMicTitle}
                className={cn(
                  "shrink-0 rounded-full transition-transform active:scale-95 motion-reduce:transition-none motion-reduce:active:scale-100",
                  mode.micLabel === null && "p-0",
                  mode.micConfirmedOn &&
                    "border-destructive/50 bg-destructive/10 text-destructive hover:bg-destructive/15 dark:border-destructive/60 dark:bg-destructive/20 dark:hover:bg-destructive/25",
                  mode.micDisabled && "cursor-not-allowed opacity-50",
                )}
              >
                {spinnerStatus ? (
                  <LoaderCircle
                    className="size-4 animate-spin motion-reduce:animate-none"
                    aria-hidden
                  />
                ) : (
                  <Mic className="size-4" aria-hidden />
                )}
                {mode.micLabel !== null && <span>{mode.micLabel}</span>}
              </Button>
            )}

            {mode.micStopping && (
              <span className="text-xs whitespace-nowrap text-muted-foreground">
                Stopping…
              </span>
            )}

            <VoiceDictationCountdown view={countdown} />

            {mode.showRecordingIndicator && (
              <span
                aria-hidden="true"
                className="pointer-events-none flex min-w-0 items-center gap-1.5"
              >
                <span className="size-2 shrink-0 rounded-full bg-destructive" />
                <VoiceDashedLevelMeter />
              </span>
            )}

            {showStatus && (
              <div
                role="status"
                aria-live="polite"
                className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 text-sm"
              >
                {mode.statusLabel !== null && (
                  <span className="flex min-w-0 items-center gap-1.5">
                    <StatusIcon
                      className={cn(
                        "size-4 shrink-0",
                        spinnerStatus
                          ? "animate-spin text-muted-foreground motion-reduce:animate-none"
                          : "text-muted-foreground",
                      )}
                      aria-hidden="true"
                    />
                    <span className="min-w-0 break-words">{mode.statusLabel}</span>
                  </span>
                )}
                {mode.showInterruption && interruption && (
                  <span
                    className="break-words text-xs text-muted-foreground"
                    title={interruption.transcript}
                  >
                    Barge-in: {VOICE_INTERRUPTION_LABEL[interruption.decision]}
                  </span>
                )}
              </div>
            )}

            {mode.showStopPlayback && (
              <Button
                type="button"
                variant="outline"
                onClick={onStopPlayback}
                className="h-9 shrink-0 rounded-full px-3 text-xs"
              >
                <Square className="size-3.5" aria-hidden="true" />
                Stop playback
              </Button>
            )}

            {micReasonNode}
          </div>
        )}

        {hasErrors && (
          <div className="order-3 flex basis-full flex-col gap-2">
            {errorNotices}
          </div>
        )}
      </>
    );
  }

  const micButton = (
    <Button
      ref={micButtonRef}
      type="button"
      variant={mode.micConfirmedOn ? "default" : "outline"}
      size="icon-lg"
      onClick={onMicClick}
      aria-disabled={mode.micDisabled || undefined}
      aria-pressed={mode.micPressed ?? undefined}
      aria-label={mode.micAriaLabel ?? undefined}
      aria-describedby={mode.micReason ? micReasonId : undefined}
      title={
        mode.micStatic
          ? "Mic off"
          : mode.micCancelling
            ? VOICE_CANCELLING_CONNECTION_LABEL
            : (mode.micReason ?? mode.micAriaLabel ?? undefined)
      }
      className={cn(
        "size-10 shrink-0 p-0 transition-transform active:scale-95 motion-reduce:transition-none motion-reduce:active:scale-100",
        mode.micConfirmedOn && "ring-2 ring-primary/40",
        mode.micDisabled && "cursor-not-allowed opacity-50",
      )}
    >
      {mode.micConfirmedOn || mode.micConnecting || mode.micCancelling ? (
        <Mic className="size-4" aria-hidden />
      ) : (
        <MicOff className="size-4" aria-hidden />
      )}
    </Button>
  );

  const micStateText =
    mode.micLabel !== null ? (
      <div className="flex items-center gap-1.5 text-xs">
        <span
          className={cn(
            "whitespace-nowrap",
            mode.micConfirmedOn ? "text-foreground" : "text-muted-foreground",
          )}
        >
          {mode.micLabel}
        </span>
        {mode.micStopping && (
          <span className="whitespace-nowrap text-muted-foreground">· Stopping…</span>
        )}
      </div>
    ) : null;

  const expanded = mode.layout === "expanded";
  const spinnerStatus = mode.micConnecting || mode.micCancelling;
  const StatusIcon = spinnerStatus ? LoaderCircle : STATE_ICON[state];

  const statusContent: ReactNode = (
    <>
      {mode.statusLabel !== null && (
        <div className="flex min-w-0 items-start gap-2 text-sm">
          <StatusIcon
            className={cn(
              "mt-0.5 size-4 shrink-0",
              spinnerStatus
                ? "animate-spin text-muted-foreground motion-reduce:animate-none"
                : "text-muted-foreground",
            )}
            aria-hidden="true"
          />
          <span className="min-w-0 break-words">{mode.statusLabel}</span>
        </div>
      )}
      {mode.showInterruption && interruption && (
        <span
          className="break-words text-xs text-muted-foreground"
          title={interruption.transcript}
        >
          Barge-in: {VOICE_INTERRUPTION_LABEL[interruption.decision]}
        </span>
      )}
    </>
  );

  const stopButton = mode.showStopPlayback ? (
    <Button
      type="button"
      variant="outline"
      size="sm"
      onClick={onStopPlayback}
      className="shrink-0"
    >
      <Square className="size-3.5" aria-hidden="true" />
      Stop playback
    </Button>
  ) : null;

  return (
    <section
      ref={settingsRootRef}
      aria-label="Voice"
      tabIndex={-1}
      className={cn(
        "outline-none",
        expanded ? "border-t bg-background px-6 py-3" : "flex items-center px-6 pt-2",
      )}
    >
      <div
        className={cn(
          "flex items-center gap-x-3 gap-y-2",
          expanded && "flex-wrap",
        )}
      >
        {mode.showMicControl && (
          <div className="flex items-center">
            <div className="flex items-center gap-2">
              {micButton}
              {expanded && (
                <div className="flex flex-col gap-1">
                  {micStateText}
                  {mode.showMeter && <VoiceLevelMeter />}
                </div>
              )}
            </div>
            {micReasonNode}
          </div>
        )}

        {expanded && (
          <>
            <VoiceDictationCountdown view={countdown} />

            <div
              role="status"
              aria-live="polite"
              className="flex min-w-0 flex-1 flex-col gap-0.5"
            >
              {statusContent}
            </div>

            {stopButton && <div className="shrink-0">{stopButton}</div>}
          </>
        )}
      </div>

      {expanded && hasErrors && (
        <div className="mt-3 flex flex-col gap-2">{errorNotices}</div>
      )}
    </section>
  );
}
