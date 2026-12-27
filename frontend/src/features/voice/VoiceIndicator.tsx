import { ErrorNotice } from "../../components/common/ErrorNotice";
import type { InterruptionDecision, VoiceState } from "../../lib/backend";
import { useVoiceStore } from "../../stores/voiceStore";
import { cn } from "cn";

const STATE_LABEL: Record<VoiceState, string> = {
  idle: "Voice idle",
  listening: "Listening…",
  capturing: "Capturing speech…",
  transcribing: "Transcribing…",
  arbitrating: "Deciding how to respond…",
  thinking: "Thinking…",
  speaking: "Speaking…",
};

const DECISION_LABEL: Record<InterruptionDecision, string> = {
  yield: "Lily stopped",
  continue: "Lily continued",
  retort: "Lily retorted",
};

/**
 * Honest state indicator driven only by Go voice.state events (no UI timers):
 * the turn state and micEnabled are shown independently.
 */
export function VoiceIndicator() {
  const available = useVoiceStore((state) => state.available);
  const state = useVoiceStore((storeState) => storeState.state);
  const micEnabled = useVoiceStore((storeState) => storeState.micEnabled);
  const error = useVoiceStore((storeState) => storeState.error);
  const statusError = useVoiceStore((storeState) => storeState.statusError);
  const interruption = useVoiceStore((storeState) => storeState.interruption);
  const loading = useVoiceStore((storeState) => storeState.loading);
  const loadStatus = useVoiceStore((storeState) => storeState.loadStatus);
  const dismissError = useVoiceStore((storeState) => storeState.dismissError);

  // A failed status request is the only voice error with a meaningful Retry.
  if (statusError) {
    return (
      <ErrorNotice
        operation="voice.status"
        diagnostic={statusError}
        onRetry={() => void loadStatus()}
        retrying={loading}
        className="max-w-sm"
      />
    );
  }

  if (!available && !error) {
    return null;
  }

  const active = state !== "idle" || micEnabled;
  if (!active && !error && !interruption) {
    return null;
  }

  return (
    <div className="flex min-w-0 flex-col items-end gap-1">
      {active && (
        <div
          role="status"
          aria-live="polite"
          className="flex items-center gap-2 text-xs text-muted-foreground"
        >
          <span
            className={cn(
              "size-2 shrink-0 rounded-full",
              state === "idle" ? "bg-muted-foreground" : "animate-pulse bg-primary",
            )}
            aria-hidden
          />
          <span>{STATE_LABEL[state]}</span>
          <span aria-hidden>·</span>
          <span className="text-foreground/80">{micEnabled ? "Mic on" : "Mic off"}</span>
        </div>
      )}

      {interruption && (
        <span className="max-w-xs truncate text-[11px] text-muted-foreground" title={interruption.transcript}>
          Barge-in: {DECISION_LABEL[interruption.decision]}
        </span>
      )}

      {error && (
        <ErrorNotice
          operation="voice.runtime"
          diagnostic={error}
          onDismiss={dismissError}
          className="max-w-sm"
        />
      )}
    </div>
  );
}
