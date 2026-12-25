import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  type KeyboardEvent as ReactKeyboardEvent,
  type RefObject,
} from "react";
import { Loader2 } from "lucide-react";
import { Button } from "../../components/ui/button";
import { cn } from "cn";
import {
  formatAttrs,
  formatCount,
  formatLevelLabel,
  JOURNAL_LEVEL_CHIP_CLASSES,
} from "./journalFormat";
import { formatRowClock } from "./journalParse";
import type { JournalDisplayRow } from "./journalRows";
import {
  JOURNAL_ROW_HEIGHT,
  revealRowScrollTop,
} from "./journalVirtual";
import { useVirtualWindow } from "./useVirtualWindow";

interface JournalListProps {
  rows: JournalDisplayRow[];
  selectableCount: number;
  selectedId: number | null;
  detailOpen: boolean;
  following: boolean;
  snapshotMode: boolean;
  newCount: number;
  loadingLabel: string | null;
  noFile: boolean;
  empty: boolean;
  emptyMessage: string;
  noMatches: boolean;
  readError: string | null;
  filePath: string;
  listElement: HTMLDivElement | null;
  setListElement: (element: HTMLDivElement | null) => void;
  retryLoadButtonRef: RefObject<HTMLButtonElement | null>;
  onRetryLoad: () => void;
  onResetFilters: () => void;
  onSelect: (itemId: number) => void;
  onViewPrevious: () => void;
  onFollowChange: (following: boolean) => void;
}

type LineRow = Extract<JournalDisplayRow, { kind: "line" }>;

const PROGRAMMATIC_SCROLL_RESET_MS = 100;

// DOM scroll mutations live in module helpers so React's immutability lint
// rule does not treat the element prop as mutated state.
function scrollListToBottom(element: HTMLElement): void {
  element.scrollTop = element.scrollHeight;
}

function scrollListTo(element: HTMLElement, top: number): void {
  element.scrollTop = top;
}

export function JournalList({
  rows,
  selectableCount,
  selectedId,
  detailOpen,
  following,
  snapshotMode,
  newCount,
  loadingLabel,
  noFile,
  empty,
  emptyMessage,
  noMatches,
  readError,
  filePath,
  listElement,
  setListElement,
  retryLoadButtonRef,
  onRetryLoad,
  onResetFilters,
  onSelect,
  onViewPrevious,
  onFollowChange,
}: JournalListProps) {
  const virtualWindow = useVirtualWindow(rows.length, listElement);
  const programmaticUntilRef = useRef(0);
  const programmaticTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const pendingFocusRef = useRef<number | null>(null);

  const markProgrammatic = useCallback((): void => {
    programmaticUntilRef.current = Date.now() + PROGRAMMATIC_SCROLL_RESET_MS;
    if (programmaticTimerRef.current !== null) {
      clearTimeout(programmaticTimerRef.current);
    }
    programmaticTimerRef.current = setTimeout(() => {
      programmaticTimerRef.current = null;
      programmaticUntilRef.current = 0;
    }, PROGRAMMATIC_SCROLL_RESET_MS);
  }, []);

  useEffect(() => {
    return () => {
      if (programmaticTimerRef.current !== null) {
        clearTimeout(programmaticTimerRef.current);
      }
    };
  }, []);

  // lineRows drive selection deltas only; display indices include separators
  // and rotation dividers so pixel offsets match the virtualized layout.
  const lineRows = useMemo(
    () => rows.filter((row): row is LineRow => row.kind === "line"),
    [rows],
  );
  const displayIndexByItemId = useMemo(() => {
    const map = new Map<number, number>();
    rows.forEach((row, index) => {
      if (row.kind === "line") {
        map.set(row.itemId, index);
      }
    });
    return map;
  }, [rows]);

  const renderedRows = useMemo(
    () => rows.slice(virtualWindow.startIndex, virtualWindow.endIndex),
    [rows, virtualWindow.startIndex, virtualWindow.endIndex],
  );

  const activeId = useMemo(() => {
    if (
      selectedId !== null &&
      renderedRows.some((row) => row.kind === "line" && row.itemId === selectedId)
    ) {
      return selectedId;
    }
    const firstLine = renderedRows.find((row): row is LineRow => row.kind === "line");
    return firstLine ? firstLine.itemId : null;
  }, [renderedRows, selectedId]);

  // Keep the newest records in view while following tail. When the detail pane
  // is open, pinning is skipped if it would hide a selected record that is not
  // near the bottom (e.g. a row selected before following was released).
  useLayoutEffect(() => {
    if (!following || !listElement) {
      return;
    }
    if (detailOpen && selectedId !== null) {
      const displayIndex = displayIndexByItemId.get(selectedId);
      if (displayIndex !== undefined) {
        const totalHeight = rows.length * JOURNAL_ROW_HEIGHT;
        const rowBottom = (displayIndex + 1) * JOURNAL_ROW_HEIGHT;
        if (rowBottom < totalHeight - listElement.clientHeight) {
          return;
        }
      }
    }
    programmaticUntilRef.current = Date.now() + PROGRAMMATIC_SCROLL_RESET_MS;
    scrollListToBottom(listElement);
  }, [following, listElement, rows, detailOpen, selectedId, displayIndexByItemId]);

  // Focus the row requested by keyboard navigation once it is rendered.
  useEffect(() => {
    const pending = pendingFocusRef.current;
    if (pending === null || !listElement) {
      return;
    }
    const row = listElement.querySelector<HTMLElement>(`[data-journal-row="${pending}"]`);
    if (row) {
      row.focus({ preventScroll: true });
      pendingFocusRef.current = null;
    }
  }, [renderedRows, listElement, selectedId]);

  // Opening the detail pane shrinks the list; keep the selected row in view.
  useLayoutEffect(() => {
    if (!detailOpen || !listElement || selectedId === null) {
      return;
    }
    const displayIndex = displayIndexByItemId.get(selectedId);
    if (displayIndex === undefined) {
      return;
    }
    const target = revealRowScrollTop(
      displayIndex,
      listElement.scrollTop,
      listElement.clientHeight,
      JOURNAL_ROW_HEIGHT,
    );
    if (target !== listElement.scrollTop) {
      markProgrammatic();
      scrollListTo(listElement, target);
    }
  }, [detailOpen, selectedId, displayIndexByItemId, listElement, markProgrammatic]);

  const handleScroll = (): void => {
    if (!listElement || snapshotMode) {
      return;
    }
    if (Date.now() < programmaticUntilRef.current) {
      return;
    }
    const atBottom =
      listElement.scrollHeight - listElement.scrollTop - listElement.clientHeight <=
      JOURNAL_ROW_HEIGHT;
    if (atBottom && !following) {
      onFollowChange(true);
    } else if (!atBottom && following) {
      onFollowChange(false);
    }
  };

  const scrollDisplayRowIntoView = useCallback(
    (displayIndex: number): void => {
      if (!listElement) {
        return;
      }
      const target = revealRowScrollTop(
        displayIndex,
        listElement.scrollTop,
        listElement.clientHeight,
        JOURNAL_ROW_HEIGHT,
      );
      if (target !== listElement.scrollTop) {
        markProgrammatic();
        scrollListTo(listElement, target);
      }
    },
    [listElement, markProgrammatic],
  );

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>): void => {
    const target = event.target as HTMLElement | null;
    const onListbox = event.target === event.currentTarget;
    const onOption = target !== null && target.closest("[data-journal-row]") !== null;
    if (!onListbox && !onOption) {
      // Let the rotation divider's button handle its own keys.
      return;
    }
    if (lineRows.length === 0) {
      return;
    }

    const anchorId = selectedId ?? activeId;
    const foundIndex =
      anchorId !== null ? lineRows.findIndex((row) => row.itemId === anchorId) : -1;
    const currentIndex = foundIndex >= 0 ? foundIndex : 0;
    const pageSize = Math.max(
      1,
      Math.floor((listElement?.clientHeight ?? 0) / JOURNAL_ROW_HEIGHT) - 1,
    );
    const moveTo = (index: number, endFollow = false): void => {
      const clamped = Math.max(0, Math.min(lineRows.length - 1, index));
      const lineRow = lineRows[clamped];
      pendingFocusRef.current = lineRow.itemId;
      const displayIndex = displayIndexByItemId.get(lineRow.itemId);
      if (displayIndex !== undefined) {
        scrollDisplayRowIntoView(displayIndex);
      }
      if (endFollow) {
        onFollowChange(true);
      } else if (clamped < lineRows.length - 1) {
        onFollowChange(false);
      }
      onSelect(lineRow.itemId);
    };

    switch (event.key) {
      case "ArrowDown":
        event.preventDefault();
        moveTo(selectedId === null ? currentIndex : currentIndex + 1);
        break;
      case "ArrowUp":
        event.preventDefault();
        moveTo(selectedId === null ? currentIndex : currentIndex - 1);
        break;
      case "PageDown":
        event.preventDefault();
        moveTo(currentIndex + pageSize);
        break;
      case "PageUp":
        event.preventDefault();
        moveTo(currentIndex - pageSize);
        break;
      case "Home":
        event.preventDefault();
        moveTo(0);
        break;
      case "End":
        event.preventDefault();
        moveTo(lineRows.length - 1, true);
        break;
      case "Enter":
      case " ": {
        const targetId = selectedId ?? activeId;
        if (targetId !== null) {
          event.preventDefault();
          onSelect(targetId);
        }
        break;
      }
      default:
        break;
    }
  };

  const renderRow = (row: JournalDisplayRow) => {
    if (row.kind === "day") {
      return (
        <div
          key={row.key}
          role="presentation"
          aria-hidden="true"
          className="flex h-7 items-center px-3 font-mono text-[11px] text-muted-foreground"
        >
          <span>── {row.dateKey} ──</span>
        </div>
      );
    }
    if (row.kind === "rotation") {
      return (
        <div
          key={row.key}
          role="presentation"
          className="flex h-7 items-center gap-2 px-3 text-xs text-muted-foreground"
        >
          <span
            className="min-w-0 truncate"
            title={`Log rotated at ${row.timeLabel} — earlier records are in the previous log`}
          >
            Log rotated at {row.timeLabel} — earlier records are in the previous log
          </span>
          <button
            type="button"
            onClick={onViewPrevious}
            className="shrink-0 rounded-sm font-medium text-foreground underline underline-offset-2 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            View previous log
          </button>
        </div>
      );
    }

    const line = row.line;
    const isRecord = line.kind === "record";
    const level = isRecord ? line.level : null;
    const selected = row.itemId === selectedId;
    const clock = isRecord ? formatRowClock(line.time) : "";
    const chipLabel = level ? formatLevelLabel(level) : "—";
    const mutedText = selected ? "text-accent-foreground/80" : "text-muted-foreground";

    return (
      <div
        key={row.key}
        role="option"
        aria-selected={selected}
        aria-posinset={row.optionIndex}
        aria-setsize={selectableCount}
        tabIndex={row.itemId === activeId ? 0 : -1}
        data-journal-row={row.itemId}
        onClick={() => onSelect(row.itemId)}
        className={cn(
          "flex h-7 cursor-default select-none items-center gap-2 border-l-2 border-transparent px-3 font-mono text-xs outline-none",
          "focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring",
          selected ? "bg-accent text-accent-foreground" : "hover:bg-muted/50",
          level === "error" && "border-destructive",
        )}
      >
        <span className={cn("w-24 shrink-0 tabular-nums", mutedText)}>{clock}</span>
        <span className="w-14 shrink-0">
          <span
            className={cn(
              "inline-flex h-5 items-center justify-center rounded-sm border px-1.5 text-[11px] tracking-wide",
              JOURNAL_LEVEL_CHIP_CLASSES[level ?? "raw"],
            )}
          >
            {chipLabel}
          </span>
        </span>
        <span className="min-w-0 flex-1 truncate">
          {isRecord ? (
            <>
              <span>{line.msg}</span>
              {line.attrs.length > 0 ? (
                <>
                  {" "}
                  <span className={mutedText}>{formatAttrs(line.attrs)}</span>
                </>
              ) : null}
            </>
          ) : (
            <span>{line.raw}</span>
          )}
        </span>
      </div>
    );
  };

  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      {loadingLabel !== null ? (
        <div
          role="status"
          className="flex flex-1 items-center justify-center gap-2 p-6 text-sm text-muted-foreground"
        >
          <Loader2 className="size-4 animate-spin" aria-hidden />
          {loadingLabel}
        </div>
      ) : readError !== null ? (
        <div
          role="alert"
          className="flex flex-1 flex-col items-center justify-center gap-2 p-6 text-center text-sm"
        >
          <p className="font-medium">Could not read the log file.</p>
          <p className="max-w-lg break-words text-muted-foreground">{readError}</p>
          <Button
            ref={retryLoadButtonRef}
            type="button"
            variant="outline"
            size="sm"
            onClick={onRetryLoad}
          >
            Retry
          </Button>
        </div>
      ) : noFile ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-1 p-6 text-center text-sm text-muted-foreground">
          <p>No log file yet — records appear here as Lily writes them.</p>
          <p className="max-w-lg break-all font-mono text-xs">{filePath}</p>
        </div>
      ) : empty ? (
        <div className="flex flex-1 items-center justify-center p-6 text-center text-sm text-muted-foreground">
          {emptyMessage}
        </div>
      ) : noMatches ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 p-6 text-center text-sm">
          <p className="text-muted-foreground">No records match the current filters.</p>
          <Button type="button" variant="outline" size="sm" onClick={onResetFilters}>
            Reset filters
          </Button>
        </div>
      ) : (
        <div
          ref={setListElement}
          role="listbox"
          aria-label="Log records"
          tabIndex={-1}
          onScroll={handleScroll}
          onKeyDown={handleKeyDown}
          className="min-h-0 flex-1 overflow-y-auto outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
        >
          <div style={{ height: virtualWindow.totalHeight }} className="relative">
            <div style={{ height: virtualWindow.offsetTop }} aria-hidden />
            {renderedRows.map(renderRow)}
            <div style={{ height: virtualWindow.offsetBottom }} aria-hidden />
          </div>
        </div>
      )}

      {!snapshotMode && !following && newCount > 0 && loadingLabel === null && readError === null ? (
        <button
          type="button"
          onClick={() => onFollowChange(true)}
          className="absolute right-4 bottom-3 z-10 inline-flex h-8 items-center gap-1.5 rounded-md border bg-primary px-3 text-xs font-medium text-primary-foreground shadow-md transition-colors hover:bg-primary/90 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          ↓ {formatCount(newCount)} new {newCount === 1 ? "record" : "records"}
        </button>
      ) : null}
    </div>
  );
}
