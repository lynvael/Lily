import { cn } from "cn";
import { useChatStore } from "../../../entities/conversation";
import { STATS_OVERALL_SELECTION, useStatsPanelStore } from "../statsPanelState";
import { contextRatio, formatPercent, formatTokens } from "../statsFormat";

const RING_RADIUS = 8;
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS;

/**
 * Compact context-occupancy indicator in the composer row: token count in
 * thousands plus a small ring (% of the stored window). Clicking opens the
 * dialogue-statistics panel with Overall selected, or closes it when open.
 */
export function ContextIndicator() {
  const context = useChatStore((state) => state.context);
  const streaming = useChatStore((state) => state.streamingMessageId !== null);
  const statsPanelOpen = useStatsPanelStore((state) => state.statsPanelOpen);
  const openStatsPanel = useStatsPanelStore((state) => state.openStatsPanel);
  const closeStatsPanel = useStatsPanelStore((state) => state.closeStatsPanel);

  if (!context) {
    return null;
  }
  const { usedTokens, windowTokens } = context;
  if (!Number.isFinite(usedTokens) || usedTokens < 0) {
    return null;
  }

  const hasWindow = Number.isFinite(windowTokens) && windowTokens > 0;
  const ratio = hasWindow ? contextRatio(usedTokens, windowTokens) : null;
  const percent = ratio != null ? formatPercent(ratio) : null;
  const action = statsPanelOpen ? "Close statistics" : "Open statistics";

  const baseLabel =
    hasWindow && ratio != null && percent
      ? `Context: ${formatTokens(usedTokens)} of ${formatTokens(windowTokens)} tokens, ${percent}. ${action}`
      : `Context: ${formatTokens(usedTokens)} tokens (window not set). ${action}`;
  const label = streaming ? `${baseLabel} Updates when the reply finishes.` : baseLabel;

  const high = ratio != null && ratio >= 0.9;
  const arc = ratio != null ? Math.min(1, Math.max(0, ratio)) : 0;
  const dashOffset = RING_CIRCUMFERENCE * (1 - arc);

  return (
    <button
      type="button"
      onClick={() => {
        if (statsPanelOpen) {
          closeStatsPanel();
        } else {
          openStatsPanel(STATS_OVERALL_SELECTION);
        }
      }}
      aria-label={label}
      aria-expanded={statsPanelOpen}
      aria-controls="stats-panel"
      title={label}
      className={cn(
        "inline-flex h-10 shrink-0 items-center gap-1.5 rounded-md px-2 text-xs text-muted-foreground transition-colors",
        "hover:bg-accent hover:text-foreground",
        "focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none",
        streaming && "opacity-70",
      )}
    >
      {hasWindow && (
        <svg
          viewBox="0 0 20 20"
          className={cn(
            "size-3.5 shrink-0",
            high ? "text-destructive" : "text-muted-foreground",
          )}
          aria-hidden="true"
        >
          <circle
            cx="10"
            cy="10"
            r={RING_RADIUS}
            fill="none"
            stroke="currentColor"
            strokeWidth="2.5"
            opacity="0.2"
          />
          <circle
            cx="10"
            cy="10"
            r={RING_RADIUS}
            fill="none"
            stroke="currentColor"
            strokeWidth="2.5"
            strokeLinecap="round"
            strokeDasharray={RING_CIRCUMFERENCE}
            strokeDashoffset={dashOffset}
            transform="rotate(-90 10 10)"
          />
        </svg>
      )}
      <span className="tabular-nums">{formatTokens(usedTokens)}</span>
    </button>
  );
}
