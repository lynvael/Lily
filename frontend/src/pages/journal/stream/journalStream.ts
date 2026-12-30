// Journal data stream controller (framework-agnostic): initial tail + chunked
// backfill, single-flight live polling with backoff, pause buffering, rotation
// seams, and snapshot (previous log) watching. React subscribes via
// useJournalStream.

import type {
  Backend,
  JournalBatch,
  JournalSource,
  JournalTail,
} from "../../../shared/api/backend";
import { errorMessage } from "../../../shared/lib/utils";
import { formatClockTime } from "../journalFormat";
import { parseJournalLine, type ParsedJournalLine } from "../journalParse";
import type { JournalItem, JournalLineItem } from "../journalRows";

export const JOURNAL_TAIL_MAX_LINES = 1000;
export const JOURNAL_TAIL_MAX_BYTES = 1024 * 1024;
export const JOURNAL_BACKFILL_CHUNK_BYTES = 256 * 1024;
export const JOURNAL_LIVE_CHUNK_BYTES = 256 * 1024;
export const JOURNAL_POLL_INTERVAL_MS = 750;
export const JOURNAL_SNAPSHOT_POLL_INTERVAL_MS = 1500;
export const JOURNAL_POLL_MAX_BACKOFF_MS = 4000;
export const JOURNAL_PAUSE_MAX_LINES = 5000;
export const JOURNAL_PAUSE_MAX_BYTES = 512 * 1024;
export const JOURNAL_PARSE_SLICE_LINES = 400;

const JOURNAL_ROTATION_NOTICE_MS = 700;
const SNAPSHOT_REPLACED_NOTE = "Previous log was replaced by a newer rotation.";

const textEncoder = new TextEncoder();

function utf8ByteLength(text: string): number {
  return textEncoder.encode(text).length;
}

function rawLinesByteLength(lines: string[]): number {
  let total = 0;
  for (const line of lines) {
    total += utf8ByteLength(line) + 1;
  }
  return total;
}

/** Missing log file errors are a state (no file yet), not a read failure. */
export function isMissingFileError(message: string): boolean {
  return /no such file|not exist|cannot find|does not exist|enoent/i.test(message);
}

/**
 * Backend contract: JournalTail.nextOffset is the byte offset after the
 * returned lines (data end). For a truncated tail, the returned lines start at
 * `liveOffset - sum(utf8 bytes + newline)` and the earlier part of the file is
 * backfilled from offset 0 up to that boundary.
 */
export function planTailLoad(tail: {
  truncated: boolean;
  fileSizeBytes: number;
  nextOffset: number;
  lines: string[];
}): { backfillEnd: number; liveOffset: number } {
  const fileSize = Number.isFinite(tail.fileSizeBytes) ? Math.max(0, tail.fileSizeBytes) : 0;
  const rawNext = Number.isFinite(tail.nextOffset) ? Math.max(0, tail.nextOffset) : fileSize;
  const liveOffset = fileSize > 0 ? Math.min(rawNext, fileSize) : rawNext;
  if (!tail.truncated) {
    return { backfillEnd: 0, liveOffset };
  }
  const tailBytes = rawLinesByteLength(tail.lines);
  return { backfillEnd: Math.max(0, liveOffset - tailBytes), liveOffset };
}

export interface JournalStreamState {
  source: JournalSource;
  loading: boolean;
  /** True after the first tail attempt settled (success, no-file or error). */
  loadedOnce: boolean;
  /** True briefly while handling a log rotation (footer "Log file is rotating…"). */
  rotating: boolean;
  items: JournalItem[];
  noFile: boolean;
  readError: string | null;
  liveError: string | null;
  paused: boolean;
  bufferedCount: number;
  bufferOverflow: boolean;
  /** Paused when the log rotated: resume reloads the new file. */
  pausedRotation: boolean;
  fileSizeBytes: number;
  /** Cumulative count of live-appended line items since the last reload. */
  liveAppendedCount: number;
  snapshotNote: string | null;
}

export function initialJournalStreamState(source: JournalSource): JournalStreamState {
  return {
    source,
    loading: true,
    loadedOnce: false,
    rotating: false,
    items: [],
    noFile: false,
    readError: null,
    liveError: null,
    paused: false,
    bufferedCount: 0,
    bufferOverflow: false,
    pausedRotation: false,
    fileSizeBytes: 0,
    liveAppendedCount: 0,
    snapshotNote: null,
  };
}

function yieldToMain(): Promise<void> {
  return new Promise((resolve) => {
    const idle = globalThis as {
      requestIdleCallback?: (callback: () => void, options?: { timeout?: number }) => number;
    };
    if (typeof idle.requestIdleCallback === "function") {
      idle.requestIdleCallback(() => resolve(), { timeout: 50 });
    } else {
      setTimeout(resolve, 0);
    }
  });
}

export interface JournalStreamOptions {
  backend: Backend;
  source: JournalSource;
  onChange: (state: JournalStreamState) => void;
}

export class JournalStream {
  private readonly backend: Backend;
  private readonly source: JournalSource;
  private readonly onChange: (state: JournalStreamState) => void;
  private readonly state: JournalStreamState;

  private prefix: JournalLineItem[] = [];
  private suffix: JournalItem[] = [];
  private generation: string | null = null;
  private liveOffset = 0;
  private snapshotEndOffset = 0;
  private pollDelay = JOURNAL_POLL_INTERVAL_MS;
  private pollTimer: ReturnType<typeof setTimeout> | null = null;
  private rotatingTimer: ReturnType<typeof setTimeout> | null = null;
  private polling = false;
  private disposed = false;
  private token = 0;
  private epoch = 0;
  private nextId = 1;
  private bufferLines: string[] = [];
  private bufferBytes = 0;

  private readonly handleVisibilityChange = (): void => {
    if (this.disposed) {
      return;
    }
    if (document.visibilityState === "hidden") {
      this.clearPollTimer();
      return;
    }
    this.schedulePoll(0);
  };

  constructor(options: JournalStreamOptions) {
    this.backend = options.backend;
    this.source = options.source;
    this.onChange = options.onChange;
    this.state = initialJournalStreamState(options.source);
  }

  start(): void {
    if (this.disposed) {
      return;
    }
    document.addEventListener("visibilitychange", this.handleVisibilityChange);
    const token = this.beginReload();
    void this.loadTail(token);
  }

  dispose(): void {
    if (this.disposed) {
      return;
    }
    this.disposed = true;
    this.token += 1;
    this.clearPollTimer();
    this.clearRotatingTimer();
    document.removeEventListener("visibilitychange", this.handleVisibilityChange);
  }

  retryLoad(): void {
    if (this.disposed) {
      return;
    }
    const token = this.beginReload();
    void this.loadTail(token);
  }

  retryLive(): void {
    if (this.disposed) {
      return;
    }
    const hadError = this.state.liveError !== null;
    this.state.liveError = null;
    this.pollDelay = JOURNAL_POLL_INTERVAL_MS;
    if (hadError) {
      this.publish();
    }
    this.clearPollTimer();
    if (this.canPoll()) {
      this.schedulePoll(0);
    }
  }

  setPaused(nextPaused: boolean): void {
    if (this.disposed || this.source !== "current") {
      return;
    }
    if (!this.state.loadedOnce || this.state.loading || this.state.readError !== null) {
      return;
    }
    if (nextPaused === this.state.paused) {
      return;
    }
    if (nextPaused) {
      this.state.paused = true;
      this.state.bufferOverflow = false;
      this.state.pausedRotation = false;
      this.state.bufferedCount = 0;
      this.bufferLines = [];
      this.bufferBytes = 0;
      this.publish();
      this.schedulePoll(JOURNAL_POLL_INTERVAL_MS);
      return;
    }

    const overflow = this.state.bufferOverflow;
    const pausedRotation = this.state.pausedRotation;
    const buffered = this.bufferLines;
    this.bufferLines = [];
    this.bufferBytes = 0;
    this.state.bufferedCount = 0;
    this.state.bufferOverflow = false;
    this.state.pausedRotation = false;
    this.state.paused = false;
    this.clearPollTimer();

    if (overflow || pausedRotation) {
      this.publish();
      this.retryLoad();
      return;
    }

    if (buffered.length > 0) {
      const parsed = buffered.map(parseJournalLine);
      const items = this.makeItems(parsed);
      this.suffix.push(...items);
      this.state.liveAppendedCount += items.length;
    }
    this.publish();
    this.schedulePoll(JOURNAL_POLL_INTERVAL_MS);
  }

  private publish(): void {
    if (this.disposed) {
      return;
    }
    this.state.items = [...this.prefix, ...this.suffix];
    this.onChange({ ...this.state });
  }

  private beginReload(): number {
    const token = ++this.token;
    this.epoch += 1;
    this.clearPollTimer();
    this.clearRotatingTimer();
    this.prefix = [];
    this.suffix = [];
    this.bufferLines = [];
    this.bufferBytes = 0;
    this.generation = null;
    this.liveOffset = 0;
    this.snapshotEndOffset = 0;
    this.pollDelay = JOURNAL_POLL_INTERVAL_MS;

    this.state.loading = true;
    this.state.loadedOnce = false;
    this.state.rotating = false;
    this.state.noFile = false;
    this.state.readError = null;
    this.state.liveError = null;
    this.state.paused = false;
    this.state.bufferedCount = 0;
    this.state.bufferOverflow = false;
    this.state.pausedRotation = false;
    this.state.fileSizeBytes = 0;
    this.state.liveAppendedCount = 0;
    this.state.snapshotNote = null;
    this.publish();
    return token;
  }

  private async loadTail(token: number): Promise<void> {
    let tail: JournalTail;
    try {
      tail = await this.backend.readJournalTail({
        source: this.source,
        maxLines: JOURNAL_TAIL_MAX_LINES,
        maxBytes: JOURNAL_TAIL_MAX_BYTES,
      });
    } catch (error) {
      if (this.disposed || token !== this.token) {
        return;
      }
      const message = errorMessage(error);
      this.state.loading = false;
      this.state.loadedOnce = true;
      if (this.source === "current" && isMissingFileError(message)) {
        this.state.noFile = true;
        this.state.readError = null;
        this.generation = null;
        this.liveOffset = 0;
        this.publish();
        this.schedulePoll(JOURNAL_POLL_INTERVAL_MS);
        return;
      }
      this.state.readError = message;
      this.publish();
      return;
    }

    if (this.disposed || token !== this.token) {
      return;
    }
    const parsed = await this.parseLines(tail.lines, token);
    if (parsed === null || this.disposed || token !== this.token) {
      return;
    }

    const plan = planTailLoad(tail);
    this.generation = tail.generation;
    this.liveOffset = plan.liveOffset;
    this.snapshotEndOffset = tail.fileSizeBytes;
    this.prefix = [];
    this.suffix = this.makeItems(parsed);
    this.state.fileSizeBytes = tail.fileSizeBytes;
    this.state.loading = false;
    this.state.loadedOnce = true;
    this.state.noFile = false;
    this.state.readError = null;
    this.state.liveError = null;
    this.publish();

    if (plan.backfillEnd > 0) {
      void this.backfill(token, plan.backfillEnd);
    }
    if (this.source === "previous") {
      this.schedulePoll(JOURNAL_SNAPSHOT_POLL_INTERVAL_MS);
      return;
    }
    this.schedulePoll(JOURNAL_POLL_INTERVAL_MS);
  }

  private async backfill(token: number, boundary: number): Promise<void> {
    const generation = this.generation;
    const epoch = this.epoch;
    if (generation === null) {
      return;
    }
    let offset = 0;
    while (!this.disposed && token === this.token && epoch === this.epoch && offset < boundary) {
      let batch: JournalBatch;
      try {
        batch = await this.backend.readJournalSince({
          source: this.source,
          offsetBytes: offset,
          generation,
          maxBytes: JOURNAL_BACKFILL_CHUNK_BYTES,
        });
      } catch (error) {
        if (this.disposed || token !== this.token || epoch !== this.epoch) {
          return;
        }
        this.state.loading = false;
        this.state.loadedOnce = true;
        this.state.readError = errorMessage(error);
        this.clearPollTimer();
        this.publish();
        return;
      }
      if (this.disposed || token !== this.token || epoch !== this.epoch) {
        return;
      }
      if (batch.rotated || batch.generation !== generation) {
        // Let the live poll observe the rotation from the loaded tail state.
        return;
      }

      const accepted: string[] = [];
      let cursor = offset;
      for (const line of batch.lines) {
        if (cursor >= boundary) {
          break;
        }
        accepted.push(line);
        cursor += utf8ByteLength(line) + 1;
      }
      if (accepted.length > 0) {
        const parsed = await this.parseLines(accepted, token);
        if (
          parsed === null ||
          this.disposed ||
          token !== this.token ||
          epoch !== this.epoch ||
          this.generation !== generation
        ) {
          return;
        }
        this.prefix.push(...this.makeItems(parsed));
        this.publish();
      }

      const next = batch.nextOffset;
      if (!(next > offset) || cursor >= boundary) {
        break;
      }
      offset = next;
      if (offset >= this.state.fileSizeBytes) {
        break;
      }
    }
  }

  private async parseLines(rawLines: string[], token: number): Promise<ParsedJournalLine[] | null> {
    if (rawLines.length <= JOURNAL_PARSE_SLICE_LINES) {
      return rawLines.map(parseJournalLine);
    }
    const parsed: ParsedJournalLine[] = [];
    for (let index = 0; index < rawLines.length; index += JOURNAL_PARSE_SLICE_LINES) {
      if (this.disposed || token !== this.token) {
        return null;
      }
      const slice = rawLines.slice(index, index + JOURNAL_PARSE_SLICE_LINES);
      for (const raw of slice) {
        parsed.push(parseJournalLine(raw));
      }
      if (index + JOURNAL_PARSE_SLICE_LINES < rawLines.length) {
        await yieldToMain();
      }
    }
    if (this.disposed || token !== this.token) {
      return null;
    }
    return parsed;
  }

  private makeItems(parsed: ParsedJournalLine[]): JournalLineItem[] {
    return parsed.map((line) => ({ kind: "line" as const, id: this.nextId++, line }));
  }

  private canPoll(): boolean {
    if (this.disposed || this.state.loading || !this.state.loadedOnce) {
      return false;
    }
    if (this.state.readError !== null) {
      return false;
    }
    if (typeof document !== "undefined" && document.visibilityState === "hidden") {
      return false;
    }
    if (
      this.source === "current" &&
      this.state.paused &&
      (this.state.bufferOverflow || this.state.pausedRotation)
    ) {
      return false;
    }
    return true;
  }

  private clearPollTimer(): void {
    if (this.pollTimer !== null) {
      clearTimeout(this.pollTimer);
      this.pollTimer = null;
    }
  }

  private clearRotatingTimer(): void {
    if (this.rotatingTimer !== null) {
      clearTimeout(this.rotatingTimer);
      this.rotatingTimer = null;
    }
  }

  private schedulePoll(delayMs: number): void {
    this.clearPollTimer();
    if (!this.canPoll()) {
      return;
    }
    this.pollTimer = setTimeout(() => {
      this.pollTimer = null;
      void this.pollOnce();
    }, Math.max(0, delayMs));
  }

  private async pollOnce(): Promise<void> {
    if (!this.canPoll() || this.polling) {
      return;
    }
    this.polling = true;
    try {
      if (this.source === "previous") {
        await this.pollSnapshot();
      } else {
        await this.pollCurrent();
      }
    } finally {
      this.polling = false;
    }
  }

  private async pollCurrent(): Promise<void> {
    const token = this.token;
    if (this.state.noFile) {
      await this.pollNoFile(token);
      return;
    }
    let batch: JournalBatch;
    try {
      batch = await this.backend.readJournalSince({
        source: "current",
        offsetBytes: this.liveOffset,
        generation: this.generation ?? "",
        maxBytes: JOURNAL_LIVE_CHUNK_BYTES,
      });
    } catch (error) {
      if (this.disposed || token !== this.token) {
        return;
      }
      const message = errorMessage(error);
      if (isMissingFileError(message)) {
        this.handleMissingCurrent();
        return;
      }
      this.failPoll(token, message);
      return;
    }
    if (this.disposed || token !== this.token) {
      return;
    }
    await this.applyCurrentBatch(batch, token);
  }

  private async pollNoFile(token: number): Promise<void> {
    let batch: JournalBatch;
    try {
      batch = await this.backend.readJournalSince({
        source: "current",
        offsetBytes: 0,
        generation: "",
        maxBytes: JOURNAL_LIVE_CHUNK_BYTES,
      });
    } catch (error) {
      if (this.disposed || token !== this.token) {
        return;
      }
      const message = errorMessage(error);
      if (isMissingFileError(message)) {
        this.schedulePoll(JOURNAL_POLL_INTERVAL_MS);
        return;
      }
      this.failPoll(token, message);
      return;
    }
    if (this.disposed || token !== this.token) {
      return;
    }
    this.state.noFile = false;
    this.generation = batch.generation;
    this.liveOffset = batch.nextOffset;
    this.state.fileSizeBytes = batch.fileSizeBytes;
    this.state.liveError = null;
    this.pollDelay = JOURNAL_POLL_INTERVAL_MS;
    this.publish();
    if (batch.lines.length > 0) {
      const ok = await this.appendLiveLines(batch.lines, token);
      if (!ok) {
        return;
      }
    }
    if (this.state.paused && this.state.bufferOverflow) {
      this.clearPollTimer();
      return;
    }
    this.schedulePoll(JOURNAL_POLL_INTERVAL_MS);
  }

  private handleMissingCurrent(): void {
    this.epoch += 1;
    this.clearPollTimer();
    this.clearRotatingTimer();
    this.prefix = [];
    this.suffix = [];
    this.bufferLines = [];
    this.bufferBytes = 0;
    this.generation = null;
    this.liveOffset = 0;
    this.pollDelay = JOURNAL_POLL_INTERVAL_MS;
    this.state.loading = false;
    this.state.loadedOnce = true;
    this.state.noFile = true;
    this.state.readError = null;
    this.state.liveError = null;
    this.state.paused = false;
    this.state.bufferedCount = 0;
    this.state.bufferOverflow = false;
    this.state.pausedRotation = false;
    this.state.rotating = false;
    this.state.fileSizeBytes = 0;
    this.publish();
    this.schedulePoll(JOURNAL_POLL_INTERVAL_MS);
  }

  private failPoll(token: number, message: string): void {
    if (this.disposed || token !== this.token) {
      return;
    }
    this.state.liveError = message;
    this.pollDelay = Math.min(
      JOURNAL_POLL_MAX_BACKOFF_MS,
      Math.max(1500, this.pollDelay * 2),
    );
    this.publish();
    this.schedulePoll(this.pollDelay);
  }

  private async applyCurrentBatch(batch: JournalBatch, token: number): Promise<void> {
    const generationChanged = this.generation !== null && batch.generation !== this.generation;
    const rotated = batch.rotated || generationChanged || this.liveOffset > batch.fileSizeBytes;
    const sizeChanged = this.state.fileSizeBytes !== batch.fileSizeBytes;
    const errorWasSet = this.state.liveError !== null;
    const wasNoFile = this.state.noFile;

    if (rotated) {
      this.generation = batch.generation;
      this.liveOffset = batch.nextOffset;
      this.state.fileSizeBytes = batch.fileSizeBytes;
      this.state.liveError = null;
      this.state.noFile = false;
      this.pollDelay = JOURNAL_POLL_INTERVAL_MS;

      if (this.state.paused) {
        this.bufferLines = [];
        this.bufferBytes = 0;
        this.state.bufferedCount = 0;
        this.state.bufferOverflow = false;
        this.state.pausedRotation = true;
        this.publish();
        this.clearPollTimer();
        return;
      }

      this.suffix.push({
        kind: "rotation",
        id: this.nextId++,
        timeLabel: formatClockTime(new Date()),
      });
      this.state.rotating = true;
      this.startRotatingClearTimer(token);
      this.publish();

      if (batch.lines.length > 0) {
        const ok = await this.appendLiveLines(batch.lines, token);
        if (!ok) {
          return;
        }
      }
      if (this.state.paused && this.state.bufferOverflow) {
        this.clearPollTimer();
        return;
      }
      this.schedulePoll(JOURNAL_POLL_INTERVAL_MS);
      return;
    }

    this.generation = batch.generation;
    this.liveOffset = batch.nextOffset;
    this.state.fileSizeBytes = batch.fileSizeBytes;
    this.state.liveError = null;
    this.pollDelay = JOURNAL_POLL_INTERVAL_MS;

    const baseChanged = sizeChanged || errorWasSet || wasNoFile;
    if (baseChanged) {
      this.publish();
    }
    if (batch.lines.length > 0) {
      const ok = await this.appendLiveLines(batch.lines, token);
      if (!ok) {
        return;
      }
    }
    if (this.state.paused && this.state.bufferOverflow) {
      this.clearPollTimer();
      return;
    }
    this.schedulePoll(this.pollDelay);
  }

  private async appendLiveLines(rawLines: string[], token: number): Promise<boolean> {
    if (this.state.paused) {
      this.bufferRawLines(rawLines);
      this.publish();
      return true;
    }
    const parsed = await this.parseLines(rawLines, token);
    if (parsed === null || this.disposed || token !== this.token) {
      return false;
    }
    if (this.state.paused) {
      this.bufferRawLines(rawLines);
      this.publish();
      return true;
    }
    const items = this.makeItems(parsed);
    if (items.length === 0) {
      return true;
    }
    this.suffix.push(...items);
    this.state.liveAppendedCount += items.length;
    this.publish();
    return true;
  }

  private bufferRawLines(rawLines: string[]): void {
    let bytes = this.bufferBytes;
    for (const line of rawLines) {
      bytes += utf8ByteLength(line) + 1;
    }
    const lineCount = this.bufferLines.length + rawLines.length;
    if (lineCount > JOURNAL_PAUSE_MAX_LINES || bytes > JOURNAL_PAUSE_MAX_BYTES) {
      this.bufferLines = [];
      this.bufferBytes = 0;
      this.state.bufferedCount = 0;
      this.state.bufferOverflow = true;
      return;
    }
    this.bufferLines.push(...rawLines);
    this.bufferBytes = bytes;
    this.state.bufferedCount = this.bufferLines.length;
  }

  private startRotatingClearTimer(token: number): void {
    this.clearRotatingTimer();
    this.rotatingTimer = setTimeout(() => {
      this.rotatingTimer = null;
      if (this.disposed || token !== this.token) {
        return;
      }
      this.state.rotating = false;
      this.publish();
    }, JOURNAL_ROTATION_NOTICE_MS);
  }

  private async pollSnapshot(): Promise<void> {
    const token = this.token;
    if (this.generation === null) {
      return;
    }
    let batch: JournalBatch;
    try {
      batch = await this.backend.readJournalSince({
        source: "previous",
        offsetBytes: this.snapshotEndOffset,
        generation: this.generation,
        maxBytes: 1,
      });
    } catch (error) {
      if (this.disposed || token !== this.token) {
        return;
      }
      this.failPoll(token, errorMessage(error));
      return;
    }
    if (this.disposed || token !== this.token) {
      return;
    }
    const replaced =
      batch.rotated ||
      batch.generation !== this.generation ||
      batch.fileSizeBytes !== this.state.fileSizeBytes;
    if (!replaced) {
      const errorWasSet = this.state.liveError !== null;
      this.state.liveError = null;
      if (errorWasSet) {
        this.publish();
      }
      this.schedulePoll(JOURNAL_SNAPSHOT_POLL_INTERVAL_MS);
      return;
    }
    await this.reloadSnapshot(token, true);
  }

  private async reloadSnapshot(token: number, replaced: boolean): Promise<void> {
    this.epoch += 1;
    let tail: JournalTail;
    try {
      tail = await this.backend.readJournalTail({
        source: "previous",
        maxLines: JOURNAL_TAIL_MAX_LINES,
        maxBytes: JOURNAL_TAIL_MAX_BYTES,
      });
    } catch (error) {
      if (this.disposed || token !== this.token) {
        return;
      }
      this.failPoll(token, errorMessage(error));
      return;
    }
    if (this.disposed || token !== this.token) {
      return;
    }
    const parsed = await this.parseLines(tail.lines, token);
    if (parsed === null || this.disposed || token !== this.token) {
      return;
    }
    const plan = planTailLoad(tail);
    this.generation = tail.generation;
    this.snapshotEndOffset = tail.fileSizeBytes;
    this.liveOffset = plan.liveOffset;
    this.prefix = [];
    this.suffix = this.makeItems(parsed);
    this.state.fileSizeBytes = tail.fileSizeBytes;
    this.state.loading = false;
    this.state.loadedOnce = true;
    this.state.noFile = false;
    this.state.readError = null;
    this.state.liveError = null;
    this.state.liveAppendedCount = 0;
    if (replaced) {
      this.state.snapshotNote = SNAPSHOT_REPLACED_NOTE;
    }
    this.publish();
    if (plan.backfillEnd > 0) {
      void this.backfill(token, plan.backfillEnd);
    }
    this.schedulePoll(JOURNAL_SNAPSHOT_POLL_INTERVAL_MS);
  }
}
