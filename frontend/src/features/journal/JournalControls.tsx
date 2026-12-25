import type { RefObject } from "react";
import { X } from "lucide-react";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Label } from "../../components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "../../components/ui/select";
import type { JournalInfo, RecordingLevel } from "../../lib/backend";
import {
  formatSavedNextStartNote,
  formatShowHint,
  JOURNAL_LEVEL_HELP,
  JOURNAL_LEVEL_NAMES,
  JOURNAL_LEVEL_VALUES,
  JOURNAL_SHOW_OPTIONS,
  type JournalShowFilter,
} from "./journalFormat";

const ENV_LOCKED_HELP = "Controlled by the LILY_LOG_LEVEL environment variable.";

interface JournalControlsProps {
  info: JournalInfo;
  levelDisplay: RecordingLevel;
  levelSaving: boolean;
  levelError: string | null;
  levelNote: "live" | "restart" | null;
  restartActiveLevel: RecordingLevel;
  savedFlash: boolean;
  onLevelChange: (level: RecordingLevel) => void;
  onRetryLevel: () => void;
  levelTriggerRef: RefObject<HTMLButtonElement | null>;
  showFilter: JournalShowFilter;
  onShowFilterChange: (filter: JournalShowFilter) => void;
  searchQuery: string;
  onSearchChange: (query: string) => void;
  searchInputRef: RefObject<HTMLInputElement | null>;
  paused: boolean;
  onTogglePause: () => void;
  following: boolean;
  onToggleFollow: () => void;
  snapshotMode: boolean;
  livDisabled: boolean;
  snapshotNote: string | null;
}

function isRecordingLevel(value: string): value is RecordingLevel {
  return value === "debug" || value === "info" || value === "warn" || value === "error";
}

function isShowFilter(value: string): value is JournalShowFilter {
  return value === "all" || value === "info" || value === "warn" || value === "error";
}

export function JournalControls({
  info,
  levelDisplay,
  levelSaving,
  levelError,
  levelNote,
  restartActiveLevel,
  savedFlash,
  onLevelChange,
  onRetryLevel,
  levelTriggerRef,
  showFilter,
  onShowFilterChange,
  searchQuery,
  onSearchChange,
  searchInputRef,
  paused,
  onTogglePause,
  following,
  onToggleFollow,
  snapshotMode,
  livDisabled,
  snapshotNote,
}: JournalControlsProps) {
  const envLocked = !info.levelEditable;
  const levelHelp = envLocked ? ENV_LOCKED_HELP : JOURNAL_LEVEL_HELP[levelDisplay];
  const showHint = formatShowHint(showFilter);
  const liveDisabled = snapshotMode || livDisabled;

  return (
    <section
      aria-label="Journal filters and controls"
      className="shrink-0 border-b bg-card/10 px-4 py-2.5"
    >
      <div className="flex flex-wrap items-start gap-x-4 gap-y-2">
        <div
          role="group"
          aria-labelledby="journal-level-heading"
          className="flex min-w-[220px] max-w-[360px] flex-1 basis-[220px] flex-col gap-1"
        >
          <Label id="journal-level-heading" htmlFor="journal-level" className="text-xs">
            Recording level
          </Label>
          <div className="flex items-center gap-2">
            <Select
              value={levelDisplay}
              onValueChange={(value) => {
                if (isRecordingLevel(value)) {
                  onLevelChange(value);
                }
              }}
              disabled={envLocked || levelSaving}
            >
              <SelectTrigger
                ref={levelTriggerRef}
                id="journal-level"
                size="sm"
                className="w-[120px]"
                aria-describedby="journal-level-help"
                aria-invalid={levelError !== null ? true : undefined}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {JOURNAL_LEVEL_VALUES.map((level) => (
                  <SelectItem key={level} value={level}>
                    {JOURNAL_LEVEL_NAMES[level]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {levelSaving ? (
              <span role="status" className="text-xs text-muted-foreground">
                Saving…
              </span>
            ) : savedFlash ? (
              <span role="status" className="text-xs text-muted-foreground">
                Saved
              </span>
            ) : null}
          </div>
          <p id="journal-level-help" className="max-w-md text-xs text-muted-foreground">
            {levelHelp}
          </p>
          {!envLocked && levelError !== null ? (
            <div role="alert" className="flex flex-wrap items-center gap-2 text-xs text-destructive">
              <span>Could not change logging level: {levelError}</span>
              <Button type="button" variant="outline" size="xs" onClick={onRetryLevel}>
                Retry
              </Button>
            </div>
          ) : !envLocked && levelNote === "restart" ? (
            <p className="text-xs text-muted-foreground">
              {formatSavedNextStartNote(restartActiveLevel)}
            </p>
          ) : !envLocked && levelNote === "live" ? (
            <p className="text-xs text-muted-foreground">
              Applies to records written from now on.
            </p>
          ) : null}
        </div>

        <div
          role="group"
          aria-labelledby="journal-show-heading"
          className="flex flex-col gap-1"
        >
          <Label id="journal-show-heading" htmlFor="journal-show" className="text-xs">
            Show
          </Label>
          <Select
            value={showFilter}
            onValueChange={(value) => {
              if (isShowFilter(value)) {
                onShowFilterChange(value);
              }
            }}
          >
            <SelectTrigger id="journal-show" size="sm" className="w-[170px]">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {JOURNAL_SHOW_OPTIONS.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div
          role="group"
          aria-label="Search records"
          className="flex min-w-[200px] flex-1 basis-[220px] flex-col gap-1 [@media(max-width:880px)]:order-4 [@media(max-width:880px)]:basis-full"
        >
          <Label htmlFor="journal-search" className="text-xs">
            Search
          </Label>
          <div className="relative">
            <Input
              ref={searchInputRef}
              id="journal-search"
              type="search"
              value={searchQuery}
              onChange={(event) => onSearchChange(event.target.value)}
              placeholder="Search records…"
              aria-label="Search log records"
              className="h-8 pr-8 text-xs [&::-webkit-search-cancel-button]:hidden md:text-xs"
            />
            {searchQuery !== "" ? (
              <button
                type="button"
                aria-label="Clear search"
                title="Clear search"
                onClick={() => {
                  onSearchChange("");
                  searchInputRef.current?.focus();
                }}
                className="absolute top-1/2 right-1 inline-flex size-6 -translate-y-1/2 items-center justify-center rounded-sm text-muted-foreground hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                <X className="size-3.5" aria-hidden />
              </button>
            ) : null}
          </div>
        </div>

        <div
          role="group"
          aria-label="Live updates"
          className="flex flex-col gap-1 [@media(max-width:880px)]:order-3"
        >
          <span
            aria-hidden
            className="h-4 select-none text-xs leading-none font-medium opacity-0"
          >
            Live
          </span>
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant={paused ? "default" : "outline"}
              size="sm"
              disabled={liveDisabled}
              title={
                snapshotMode
                  ? "Not available for a saved log"
                  : paused
                    ? "Resume live updates"
                    : "Pause live updates"
              }
              onClick={onTogglePause}
            >
              {paused ? "Resume" : "Pause"}
            </Button>
            <Button
              type="button"
              variant={following ? "default" : "outline"}
              size="sm"
              disabled={liveDisabled}
              title={
                snapshotMode
                  ? "Not available for a saved log"
                  : following
                    ? "Stop following the tail"
                    : "Follow the tail"
              }
              onClick={onToggleFollow}
            >
              {following ? "Following" : "Follow tail"}
            </Button>
          </div>
        </div>
      </div>

      {showHint !== null || snapshotNote !== null ? (
        <div className="mt-1.5 space-y-1">
          {showHint !== null ? (
            <p className="text-xs text-muted-foreground">{showHint}</p>
          ) : null}
          {snapshotNote !== null ? (
            <p role="status" className="text-xs text-muted-foreground">
              {snapshotNote}
            </p>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
