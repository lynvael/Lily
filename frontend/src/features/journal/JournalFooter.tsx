import type { ReactNode } from "react";
import { Button } from "../../components/ui/button";
import type { JournalSource } from "../../lib/backend";
import {
  formatCount,
  formatRecordCounts,
  formatTotalRecords,
  sourceLabel,
} from "./journalFormat";
import { JOURNAL_PAUSE_MAX_LINES } from "./journalStream";

interface JournalFooterProps {
  source: JournalSource;
  snapshotMode: boolean;
  paused: boolean;
  bufferedCount: number;
  bufferOverflow: boolean;
  pausedRotation: boolean;
  following: boolean;
  rotating: boolean;
  liveError: string | null;
  shownCount: number;
  totalCount: number;
  levelSaving: boolean;
  levelError: string | null;
  savedFlash: boolean;
  onRetryLive: () => void;
  onBackToCurrent: () => void;
}

function Separator() {
  return (
    <span aria-hidden className="mx-1.5 text-border">
      ·
    </span>
  );
}

export function JournalFooter({
  source,
  snapshotMode,
  paused,
  bufferedCount,
  bufferOverflow,
  pausedRotation,
  following,
  rotating,
  liveError,
  shownCount,
  totalCount,
  levelSaving,
  levelError,
  savedFlash,
  onRetryLive,
  onBackToCurrent,
}: JournalFooterProps) {
  const statusSegments: ReactNode[] = [];
  let action: ReactNode | null = null;

  if (snapshotMode) {
    statusSegments.push(<span key="snapshot">Snapshot</span>);
    statusSegments.push(<span key="snapshot-source">{sourceLabel(source)}</span>);
    statusSegments.push(<span key="snapshot-count">{formatTotalRecords(totalCount)}</span>);
    action = (
      <button
        type="button"
        onClick={onBackToCurrent}
        className="rounded-sm font-medium text-foreground underline underline-offset-2 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        Back to current log
      </button>
    );
  } else if (liveError !== null) {
    statusSegments.push(<span key="live-error">Live updates stopped — {liveError}</span>);
    statusSegments.push(<span key="counts">{formatRecordCounts(shownCount, totalCount)}</span>);
    action = (
      <Button type="button" variant="outline" size="xs" onClick={onRetryLive}>
        Retry
      </Button>
    );
  } else if (paused) {
    const pausedText = pausedRotation
      ? "Paused — log rotated; resume to reload"
      : bufferOverflow
        ? `Paused — ${formatCount(JOURNAL_PAUSE_MAX_LINES)}+ new records`
        : `Paused — ${formatCount(bufferedCount)} new ${bufferedCount === 1 ? "record" : "records"}`;
    statusSegments.push(<span key="paused">{pausedText}</span>);
    statusSegments.push(<span key="counts">{formatRecordCounts(shownCount, totalCount)}</span>);
  } else if (rotating) {
    statusSegments.push(<span key="rotating">Log file is rotating…</span>);
    statusSegments.push(<span key="counts">{formatRecordCounts(shownCount, totalCount)}</span>);
  } else {
    statusSegments.push(
      <span key="live" className="inline-flex items-center">
        <span aria-hidden className="mr-1 text-primary">
          ●
        </span>
        Live
      </span>,
    );
    statusSegments.push(
      <span key="following">{following ? "Following" : "Not following"}</span>,
    );
    statusSegments.push(<span key="counts">{formatRecordCounts(shownCount, totalCount)}</span>);
  }

  if (levelSaving) {
    statusSegments.push(<span key="level-status">Saving…</span>);
  } else if (levelError !== null) {
    statusSegments.push(<span key="level-status">Could not change logging level</span>);
  } else if (savedFlash) {
    statusSegments.push(<span key="level-status">Saved</span>);
  }

  return (
    <footer className="shrink-0 border-t bg-card/20 px-4 py-1.5 text-xs text-muted-foreground">
      <div className="flex flex-wrap items-center gap-y-1">
        <div
          role="status"
          aria-live="polite"
          className="inline-flex flex-wrap items-center gap-y-1"
        >
          {statusSegments.map((segment, index) => (
            <span key={index} className="inline-flex items-center">
              {index > 0 ? <Separator /> : null}
              {segment}
            </span>
          ))}
        </div>
        {action !== null ? (
          <span className="inline-flex items-center">
            <Separator />
            {action}
          </span>
        ) : null}
      </div>
    </footer>
  );
}
