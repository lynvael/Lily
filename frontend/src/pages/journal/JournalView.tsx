import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { getBackend, type JournalInfo, type JournalSource, type RecordingLevel } from "../../shared/api/backend";
import { errorMessage } from "../../shared/lib/utils";
import { copyTextToClipboard } from "./journalCopy";
import { JournalControls } from "./controls/JournalControls";
import { JournalDetail } from "./JournalDetail";
import { JournalFooter } from "./controls/JournalFooter";
import { JournalHeader } from "./controls/JournalHeader";
import { JournalList } from "./list/JournalList";
import {
  detailTextForLine,
  formatCount,
} from "./journalFormat";
import { buildJournalRows, type JournalDisplayRow } from "./journalRows";
import type { ParsedJournalLine } from "./journalParse";
import { useJournalStream } from "./stream/useJournalStream";

interface JournalViewProps {
  info: JournalInfo;
  onRecordingLevelSaved: (level: RecordingLevel) => void;
  onRefreshInfo: () => void;
}

type CopyNotice = { kind: "idle" | "copied" | "error"; text: string };

const EMPTY_COPY_NOTICE: CopyNotice = { kind: "idle", text: "" };

function useDebouncedValue<T>(value: T, delayMs: number): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(value), delayMs);
    return () => clearTimeout(timer);
  }, [value, delayMs]);
  return debounced;
}

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) {
    return false;
  }
  const tag = target.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || target.isContentEditable;
}

function selectedText(): string {
  if (typeof window === "undefined" || !window.getSelection) {
    return "";
  }
  return window.getSelection()?.toString() ?? "";
}

export function JournalView({
  info,
  onRecordingLevelSaved,
  onRefreshInfo,
}: JournalViewProps) {
  const [source, setSource] = useState<JournalSource>("current");
  const stream = useJournalStream(source);
  const snapshotMode = source === "previous";

  const [showFilter, setShowFilter] = useState<"all" | "info" | "warn" | "error">("all");
  const [searchQuery, setSearchQuery] = useState("");
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const [detailOpen, setDetailOpen] = useState(false);
  const [following, setFollowing] = useState(true);
  const [newCount, setNewCount] = useState(0);
  const [listElement, setListElement] = useState<HTMLDivElement | null>(null);
  const [copyNotice, setCopyNotice] = useState<CopyNotice>(EMPTY_COPY_NOTICE);
  const [locationError, setLocationError] = useState<string | null>(null);
  const [levelChoice, setLevelChoice] = useState<RecordingLevel | null>(null);
  const [levelRetry, setLevelRetry] = useState<RecordingLevel | null>(null);
  const [levelSaving, setLevelSaving] = useState(false);
  const [levelError, setLevelError] = useState<string | null>(null);
  const [levelNote, setLevelNote] = useState<"live" | "restart" | null>(() =>
    info.levelEditable && (info.restartRequired || !info.appliesLive) ? "restart" : null,
  );
  const [restartActiveLevel, setRestartActiveLevel] = useState<RecordingLevel>(
    info.recordingLevel,
  );
  const [savedFlash, setSavedFlash] = useState(false);

  const searchInputRef = useRef<HTMLInputElement | null>(null);
  const levelTriggerRef = useRef<HTMLButtonElement | null>(null);
  const retryLoadButtonRef = useRef<HTMLButtonElement | null>(null);
  const locationAttemptRef = useRef(0);
  const copyTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const savedFlashTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const initialFocusDoneRef = useRef(false);
  const detailWasOpenRef = useRef(false);
  const lastLiveCountRef = useRef(0);
  const aliveRef = useRef(true);

  useEffect(() => {
    aliveRef.current = true;
    return () => {
      aliveRef.current = false;
      if (copyTimerRef.current !== null) {
        clearTimeout(copyTimerRef.current);
      }
      if (savedFlashTimerRef.current !== null) {
        clearTimeout(savedFlashTimerRef.current);
      }
    };
  }, []);

  const levelDisplay = levelChoice ?? info.recordingLevel;
  const infoRestartRequired =
    info.levelEditable && (info.restartRequired || !info.appliesLive);
  const effectiveLevelNote = levelNote ?? (infoRestartRequired ? "restart" : null);
  const effectiveRestartActiveLevel =
    levelNote === "restart" ? restartActiveLevel : info.recordingLevel;
  const items = stream.state.items;
  const loading = !stream.state.loadedOnce || stream.state.loading;

  const rowsResult = useMemo(
    () => buildJournalRows(items, showFilter, searchQuery),
    [items, showFilter, searchQuery],
  );

  const visibleSelectedId = useMemo(() => {
    if (selectedId === null) {
      return null;
    }
    return rowsResult.rows.some((row) => row.kind === "line" && row.itemId === selectedId)
      ? selectedId
      : null;
  }, [rowsResult.rows, selectedId]);

  const selectedLine: ParsedJournalLine | null = useMemo(() => {
    if (visibleSelectedId === null) {
      return null;
    }
    for (const item of items) {
      if (item.kind === "line" && item.id === visibleSelectedId) {
        return item.line;
      }
    }
    return null;
  }, [items, visibleSelectedId]);

  const showDetail = detailOpen && selectedLine !== null;
  const totalLineCount = rowsResult.totalLineCount;
  const shownLineCount = rowsResult.shownLineCount;
  const empty =
    !loading &&
    stream.state.readError === null &&
    !stream.state.noFile &&
    totalLineCount === 0 &&
    items.length === 0;
  const noMatches =
    !loading &&
    stream.state.readError === null &&
    !stream.state.noFile &&
    totalLineCount > 0 &&
    !rowsResult.rows.some((row) => row.kind === "line");

  const countsKey = `${shownLineCount}|${totalLineCount}`;
  const debouncedCountsKey = useDebouncedValue(countsKey, 500);
  const [debouncedShown, debouncedTotal] = useMemo(() => {
    const [shown, total] = debouncedCountsKey.split("|").map(Number);
    return [Number.isFinite(shown) ? shown : 0, Number.isFinite(total) ? total : 0];
  }, [debouncedCountsKey]);

  const filePath = snapshotMode ? info.backupPath : info.logPath;
  const headerFileSizeBytes = snapshotMode
    ? stream.state.fileSizeBytes
    : stream.state.loadedOnce
      ? stream.state.fileSizeBytes
      : info.fileSizeBytes;
  const emptyMessage =
    stream.state.fileSizeBytes > 0
      ? "The log file has no complete lines yet — records appear here once a line finishes writing."
      : "The log file is empty — Lily writes records to this file as it runs.";

  const showCopyNotice = useCallback((kind: "copied" | "error", text: string): void => {
    if (!aliveRef.current) {
      return;
    }
    setCopyNotice({ kind, text });
    if (copyTimerRef.current !== null) {
      clearTimeout(copyTimerRef.current);
    }
    copyTimerRef.current = setTimeout(
      () => {
        if (aliveRef.current) {
          setCopyNotice(EMPTY_COPY_NOTICE);
        }
      },
      kind === "copied" ? 2000 : 5000,
    );
  }, []);

  const copyRawLine = useCallback(
    (raw: string, notice: string): void => {
      void copyTextToClipboard(raw)
        .then(() => showCopyNotice("copied", notice))
        .catch(() => showCopyNotice("error", "Could not copy to clipboard."));
    },
    [showCopyNotice],
  );

  const focusListRow = useCallback(
    (itemId: number | null): void => {
      requestAnimationFrame(() => {
        if (!aliveRef.current) {
          return;
        }
        if (listElement) {
          const row =
            itemId !== null
              ? listElement.querySelector<HTMLElement>(`[data-journal-row="${itemId}"]`)
              : null;
          if (row) {
            row.focus();
          } else {
            listElement.focus();
          }
          return;
        }
        if (info.levelEditable) {
          levelTriggerRef.current?.focus();
        }
      });
    },
    [listElement, info.levelEditable],
  );

  // Follow tail / new-record counter.
  const liveAppendedCount = stream.state.liveAppendedCount;
  useEffect(() => {
    const previous = lastLiveCountRef.current;
    lastLiveCountRef.current = liveAppendedCount;
    const delta = liveAppendedCount - previous;
    if (delta > 0 && !following && !snapshotMode) {
      setNewCount((count) => count + delta);
    }
  }, [liveAppendedCount, following, snapshotMode]);

  const handleFollowChange = useCallback((next: boolean): void => {
    setFollowing(next);
    if (next) {
      setNewCount(0);
    }
  }, []);

  // Focus returns to the list row after the detail pane closes.
  useEffect(() => {
    const wasOpen = detailWasOpenRef.current;
    detailWasOpenRef.current = showDetail;
    if (wasOpen && !showDetail) {
      focusListRow(visibleSelectedId);
    }
  }, [showDetail, visibleSelectedId, focusListRow]);

  // Initial focus: list when records exist, otherwise the primary action.
  useEffect(() => {
    if (initialFocusDoneRef.current) {
      return;
    }
    const state = stream.state;
    if (state.loading || !state.loadedOnce) {
      return;
    }
    const raf = requestAnimationFrame(() => {
      if (!aliveRef.current || initialFocusDoneRef.current) {
        return;
      }
      initialFocusDoneRef.current = true;
      if (rowsResult.selectableCount > 0) {
        focusListRow(visibleSelectedId);
        return;
      }
      if (state.readError !== null) {
        retryLoadButtonRef.current?.focus();
        return;
      }
      if (info.levelEditable) {
        levelTriggerRef.current?.focus();
      }
    });
    return () => cancelAnimationFrame(raf);
  }, [stream.state, rowsResult.selectableCount, focusListRow, visibleSelectedId, info.levelEditable]);

  const handleSourceChange = (next: JournalSource): void => {
    if (next === source) {
      return;
    }
    setSource(next);
    setSelectedId(null);
    setDetailOpen(false);
    setNewCount(0);
    setFollowing(true);
    setCopyNotice(EMPTY_COPY_NOTICE);
    locationAttemptRef.current += 1;
    setLocationError(null);
    lastLiveCountRef.current = 0;
    onRefreshInfo();
  };

  const handleSelect = useCallback((itemId: number): void => {
    setSelectedId(itemId);
    setDetailOpen(true);
  }, []);

  useEffect(() => {
    if (stream.state.rotating || stream.state.pausedRotation || stream.state.snapshotNote !== null) {
      onRefreshInfo();
    }
  }, [
    stream.state.rotating,
    stream.state.pausedRotation,
    stream.state.snapshotNote,
    onRefreshInfo,
  ]);

  const handleResetFilters = (): void => {
    setSearchQuery("");
    setShowFilter("all");
  };

  const handleCopyVisible = (): void => {
    const rawLines = rowsResult.rows
      .filter((row): row is Extract<JournalDisplayRow, { kind: "line" }> => row.kind === "line")
      .map((row) => row.line.raw);
    if (rawLines.length === 0) {
      return;
    }
    void copyTextToClipboard(rawLines.join("\n"))
      .then(() =>
        showCopyNotice(
          "copied",
          `Copied ${formatCount(rawLines.length)} ${rawLines.length === 1 ? "record" : "records"}`,
        ),
      )
      .catch(() => showCopyNotice("error", "Could not copy to clipboard."));
  };

  const handleOpenLocation = (): void => {
    const attempt = ++locationAttemptRef.current;
    void getBackend()
      .openJournalLocation(source)
      .then(
        () => {
          if (aliveRef.current && attempt === locationAttemptRef.current) {
            setLocationError(null);
          }
        },
        (error: unknown) => {
          if (aliveRef.current && attempt === locationAttemptRef.current) {
            setLocationError(errorMessage(error));
          }
        },
      );
  };

  const saveRecordingLevel = (next: RecordingLevel, activeBefore: RecordingLevel): void => {
    if (!aliveRef.current || levelSaving) {
      return;
    }
    const retryingFailedLevel = levelRetry === next;
    setLevelChoice(next);
    setLevelRetry(null);
    if (!retryingFailedLevel) {
      setLevelError(null);
    }
    setLevelNote(null);
    setLevelSaving(true);
    void getBackend()
      .setRecordingLevel(next)
      .then((result) => {
        if (!aliveRef.current) {
          return;
        }
        setLevelSaving(false);
        setLevelChoice(null);
        setLevelRetry(null);
        setLevelError(null);
        onRecordingLevelSaved(result.recordingLevel);
        if (result.appliedLive) {
          setLevelNote("live");
        } else {
          setRestartActiveLevel(activeBefore);
          setLevelNote("restart");
        }
        onRefreshInfo();
        setSavedFlash(true);
        if (savedFlashTimerRef.current !== null) {
          clearTimeout(savedFlashTimerRef.current);
        }
        savedFlashTimerRef.current = setTimeout(() => {
          if (aliveRef.current) {
            setSavedFlash(false);
          }
        }, 2000);
      })
      .catch((error: unknown) => {
        if (!aliveRef.current) {
          return;
        }
        setLevelSaving(false);
        setLevelChoice(null);
        setLevelRetry(next);
        setLevelError(errorMessage(error));
      });
  };

  const handleLevelChange = (next: RecordingLevel): void => {
    if (!info.levelEditable || levelSaving) {
      return;
    }
    const displayed = levelChoice ?? info.recordingLevel;
    if (next === displayed && levelError === null) {
      return;
    }
    saveRecordingLevel(next, info.recordingLevel);
  };

  const handleRetryLevel = (): void => {
    if (levelRetry === null || levelSaving) {
      return;
    }
    saveRecordingLevel(levelRetry, info.recordingLevel);
  };

  // Global shortcuts: Ctrl+F search, Esc, c / Ctrl+C selected raw record.
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.isComposing || event.repeat) {
        return;
      }
      if ((event.ctrlKey || event.metaKey) && !event.altKey && event.code === "KeyF") {
        event.preventDefault();
        searchInputRef.current?.focus();
        searchInputRef.current?.select();
        return;
      }
      if (event.key === "Escape") {
        if (event.defaultPrevented) {
          return;
        }
        const active = document.activeElement;
        if (active === searchInputRef.current) {
          event.preventDefault();
          if (searchQuery !== "") {
            setSearchQuery("");
          }
          window.setTimeout(() => {
            if (!aliveRef.current) {
              return;
            }
            const listBox = document.querySelector<HTMLElement>(
              '[role="listbox"][aria-label="Log records"]',
            );
            if (listBox) {
              listBox.focus();
            } else if (info.levelEditable) {
              levelTriggerRef.current?.focus();
            }
          }, 0);
          return;
        }
        if (showDetail) {
          event.preventDefault();
          setDetailOpen(false);
        }
        return;
      }

      const selection = selectedText();
      if (selection !== "") {
        return;
      }
      const editable = isEditableTarget(event.target);
      if (editable) {
        return;
      }
      const isPlainC =
        !event.ctrlKey &&
        !event.metaKey &&
        !event.altKey &&
        !event.shiftKey &&
        event.key.toLowerCase() === "c";
      const isCtrlC =
        (event.ctrlKey || event.metaKey) && !event.altKey && event.code === "KeyC";
      if ((isPlainC || isCtrlC) && selectedLine !== null) {
        event.preventDefault();
        copyRawLine(selectedLine.raw, "Copied raw line");
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [searchQuery, showDetail, selectedLine, info.levelEditable, copyRawLine]);

  const handleCopyRecord = (): void => {
    if (selectedLine === null) {
      return;
    }
    void copyTextToClipboard(detailTextForLine(selectedLine))
      .then(() => showCopyNotice("copied", "Copied record"))
      .catch(() => showCopyNotice("error", "Could not copy to clipboard."));
  };

  const handleCopyRawSelected = (): void => {
    if (selectedLine === null) {
      return;
    }
    copyRawLine(selectedLine.raw, "Copied raw line");
  };

  return (
    <div className="flex h-dvh flex-col overflow-hidden bg-background text-foreground">
      <JournalHeader
        info={info}
        source={source}
        filePath={filePath}
        fileSizeBytes={headerFileSizeBytes}
        visibleCount={shownLineCount}
        copyNotice={copyNotice}
        locationError={locationError}
        onSourceChange={handleSourceChange}
        onCopyVisible={handleCopyVisible}
        onOpenLocation={handleOpenLocation}
      />
      <JournalControls
        info={info}
        levelDisplay={levelDisplay}
        levelSaving={levelSaving}
        levelError={levelError}
        levelNote={effectiveLevelNote}
        restartActiveLevel={effectiveRestartActiveLevel}
        savedFlash={savedFlash}
        onLevelChange={handleLevelChange}
        onRetryLevel={handleRetryLevel}
        levelTriggerRef={levelTriggerRef}
        showFilter={showFilter}
        onShowFilterChange={setShowFilter}
        searchQuery={searchQuery}
        onSearchChange={setSearchQuery}
        searchInputRef={searchInputRef}
        paused={stream.state.paused}
        onTogglePause={() => stream.setPaused(!stream.state.paused)}
        following={following}
        onToggleFollow={() => handleFollowChange(!following)}
        snapshotMode={snapshotMode}
        livDisabled={loading || stream.state.readError !== null}
        snapshotNote={stream.state.snapshotNote}
      />
      <div className="flex min-h-0 flex-1 flex-col">
        <JournalList
          rows={rowsResult.rows}
          selectableCount={rowsResult.selectableCount}
          selectedId={visibleSelectedId}
          detailOpen={showDetail}
          following={following}
          snapshotMode={snapshotMode}
          newCount={newCount}
          loadingLabel={loading ? "Loading log…" : null}
          noFile={stream.state.noFile}
          empty={empty}
          emptyMessage={emptyMessage}
          noMatches={noMatches}
          readError={stream.state.readError}
          filePath={filePath}
          listElement={listElement}
          setListElement={setListElement}
          retryLoadButtonRef={retryLoadButtonRef}
          onRetryLoad={stream.retryLoad}
          onResetFilters={handleResetFilters}
          onSelect={handleSelect}
          onViewPrevious={() => handleSourceChange("previous")}
          onFollowChange={handleFollowChange}
        />
        {showDetail && selectedLine !== null ? (
          <JournalDetail
            line={selectedLine}
            onCopyRecord={handleCopyRecord}
            onCopyRawLine={handleCopyRawSelected}
            onClose={() => setDetailOpen(false)}
          />
        ) : null}
      </div>
      <JournalFooter
        source={source}
        snapshotMode={snapshotMode}
        paused={stream.state.paused}
        bufferedCount={stream.state.bufferedCount}
        bufferOverflow={stream.state.bufferOverflow}
        pausedRotation={stream.state.pausedRotation}
        following={following}
        rotating={stream.state.rotating}
        liveError={stream.state.liveError}
        shownCount={snapshotMode ? totalLineCount : debouncedShown}
        totalCount={snapshotMode ? totalLineCount : debouncedTotal}
        levelSaving={levelSaving}
        savedFlash={savedFlash}
        onRetryLive={stream.retryLive}
        onBackToCurrent={() => handleSourceChange("current")}
      />
    </div>
  );
}
