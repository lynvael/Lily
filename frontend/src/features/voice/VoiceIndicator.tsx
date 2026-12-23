import { X } from "lucide-react";
import { Button } from "../../components/ui/button";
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
  const interruption = useVoiceStore((storeState) => storeState.interruption);
  const loading = useVoiceStore((storeState) => storeState.loading);
  const loadStatus = useVoiceStore((storeState) => storeState.loadStatus);
  const dismissError = useVoiceStore((storeState) => storeState.dismissError);

  // A failed status request must stay visible even though voice is unavailable.
  if (!available) {
    if (!error) {
      return null;
    }
    return (
      <div
        role="alert"
        className="flex max-w-sm items-center gap-2 text-xs text-destructive"
      >
        <span className="truncate" title={error}>
          {error}
        </span>
        <Button
          variant="outline"
          size="xs"
          onClick={() => void loadStatus()}
          disabled={loading}
        >
          Retry
        </Button>
      </div>
    );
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
        <span
          role="alert"
          className="flex max-w-xs items-center gap-1.5 text-xs text-destructive"
        >
          <span className="truncate" title={error}>
            {error}
          </span>
          <button
            type="button"
            aria-label="Dismiss voice error"
            onClick={dismissError}
            className="shrink-0 rounded p-0.5 text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <X className="size-3" aria-hidden />
          </button>
        </span>
      )}
    </div>
  );
}
