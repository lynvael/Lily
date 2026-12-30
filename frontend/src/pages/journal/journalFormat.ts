// Display formatting and filter helpers for the Journal window. Pure module:
// no React and no backend calls.

import type { JournalSource } from "../../shared/api/backend";
// Explicit .ts extensions keep this pure module importable by node:test.
import {
  formatDetailTime,
  type JournalLevel,
  type JournalRecordLine,
  type ParsedJournalLine,
} from "./journalParse.ts";

export type { JournalLevel } from "./journalParse.ts";

export type JournalShowFilter = "all" | "info" | "warn" | "error";

export const JOURNAL_LEVEL_VALUES: readonly JournalLevel[] = [
  "debug",
  "info",
  "warn",
  "error",
];

export const JOURNAL_LEVEL_NAMES: Record<JournalLevel, string> = {
  debug: "Debug",
  info: "Info",
  warn: "Warn",
  error: "Error",
};

export const JOURNAL_LEVEL_LABELS: Record<JournalLevel, string> = {
  debug: "DEBUG",
  info: "INFO",
  warn: "WARN",
  error: "ERROR",
};

const LEVEL_RANK: Record<JournalLevel, number> = {
  debug: 0,
  info: 1,
  warn: 2,
  error: 3,
};

export const JOURNAL_LEVEL_HELP: Record<JournalLevel, string> = {
  debug:
    "Records Debug and above — everything, including voice diagnostics — to lily.log and stderr.",
  info: "Records Info, Warn and Error to lily.log and stderr.",
  warn: "Records Warn and Error only to lily.log and stderr.",
  error: "Records Error only to lily.log and stderr.",
};

/** Level chip styling per level; raw/unknown lines use the neutral chip. */
export const JOURNAL_LEVEL_CHIP_CLASSES: Record<JournalLevel | "raw", string> = {
  debug: "border-border bg-muted text-muted-foreground",
  info: "border-border bg-secondary text-secondary-foreground",
  warn: "border-warning bg-warning text-warning-foreground",
  error: "border-destructive bg-destructive text-destructive-foreground",
  raw: "border-border bg-muted text-muted-foreground",
};

export const JOURNAL_SOURCE_LABELS: Record<JournalSource, string> = {
  current: "Current log (lily.log)",
  previous: "Previous log (lily.log.1)",
};

export const JOURNAL_SHOW_OPTIONS: { value: JournalShowFilter; label: string }[] = [
  { value: "all", label: "All levels (Debug)" },
  { value: "info", label: "Info and above" },
  { value: "warn", label: "Warn and above" },
  { value: "error", label: "Error only" },
];

/** 0.95 of the configured cap counts as "rotates soon". */
export const JOURNAL_NEAR_CAP_RATIO = 0.95;

export function sourceLabel(source: JournalSource): string {
  return JOURNAL_SOURCE_LABELS[source];
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return "0 B";
  }
  const units = ["B", "KiB", "MiB", "GiB"] as const;
  let value = bytes;
  let unitIndex = 0;
  while (value >= 1024 && unitIndex < units.length - 1) {
    value /= 1024;
    unitIndex += 1;
  }
  if (unitIndex === 0) {
    return `${Math.round(value)} B`;
  }
  const rounded = Number(value.toFixed(1));
  const text = Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1);
  return `${text} ${units[unitIndex]}`;
}

export function formatJournalSizeLine(fileSizeBytes: number, maxFileSizeBytes: number): string {
  const size = Number.isFinite(fileSizeBytes) && fileSizeBytes > 0 ? fileSizeBytes : 0;
  if (!Number.isFinite(maxFileSizeBytes) || maxFileSizeBytes <= 0) {
    return formatBytes(size);
  }
  const base = `${formatBytes(size)} of ${formatBytes(maxFileSizeBytes)}`;
  return size / maxFileSizeBytes >= JOURNAL_NEAR_CAP_RATIO ? `${base} — rotates soon` : base;
}

/** Thousands separators without locale dependence: 1284 → "1,284". */
export function formatCount(value: number): string {
  const rounded = Number.isFinite(value) ? Math.max(0, Math.trunc(value)) : 0;
  return String(rounded).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

export function formatRecordCounts(shown: number, total: number): string {
  const noun = total === 1 ? "record" : "records";
  return `${formatCount(shown)} shown of ${formatCount(total)} ${noun}`;
}

export function formatTotalRecords(total: number): string {
  return `${formatCount(total)} ${total === 1 ? "record" : "records"}`;
}

export interface PausedStatus {
  pausedRotation: boolean;
  bufferOverflow: boolean;
  bufferedCount: number;
}

export function formatPausedStatus(status: PausedStatus): string {
  if (status.pausedRotation) {
    return "Paused — log rotated; resume to reload";
  }
  if (status.bufferOverflow) {
    return "Paused — new records exceed the buffer; resume to reload";
  }
  const count = Number.isFinite(status.bufferedCount)
    ? Math.max(0, Math.trunc(status.bufferedCount))
    : 0;
  return `Paused — ${formatCount(count)} new ${count === 1 ? "record" : "records"}`;
}

export function formatLevelName(level: JournalLevel): string {
  return JOURNAL_LEVEL_NAMES[level];
}

export function formatLevelLabel(level: JournalLevel): string {
  return JOURNAL_LEVEL_LABELS[level];
}

export function formatAttrs(attrs: { key: string; value: string }[]): string {
  return attrs.map((attr) => `${attr.key}=${attr.value}`).join(" ");
}

export function prettyRecordJson(record: JournalRecordLine): string {
  try {
    return JSON.stringify(record.json, null, 2);
  } catch {
    return record.raw;
  }
}

/** Text shown in the detail pane: pretty JSON for records, raw line otherwise. */
export function detailTextForLine(line: ParsedJournalLine): string {
  return line.kind === "record" ? prettyRecordJson(line) : line.raw;
}

export function detailHeaderTime(line: ParsedJournalLine): string {
  if (line.kind === "raw") {
    return "—";
  }
  return formatDetailTime(line.time);
}

export function detailHeaderMessage(line: ParsedJournalLine): string {
  return line.kind === "record" ? line.msg : line.raw;
}

/** Raw lines carry no level: they pass only the "All levels" filter. */
export function passesShowFilter(line: ParsedJournalLine, show: JournalShowFilter): boolean {
  if (line.kind !== "record") {
    return show === "all";
  }
  if (show === "all") {
    return true;
  }
  const minimum = show === "info" ? 1 : show === "warn" ? 2 : 3;
  return LEVEL_RANK[line.level] >= minimum;
}

export function formatShowHint(show: JournalShowFilter): string | null {
  switch (show) {
    case "info":
      return "Showing Info and above — lower-level records are hidden.";
    case "warn":
      return "Showing Warn and above — lower-level records are hidden.";
    case "error":
      return "Showing Error only — lower-level records are hidden.";
    default:
      return null;
  }
}

export function matchesSearch(line: ParsedJournalLine, normalizedQuery: string): boolean {
  if (normalizedQuery === "") {
    return true;
  }
  return line.raw.toLowerCase().includes(normalizedQuery);
}

/** Keep path start and end; drop the middle when it exceeds maxLength chars. */
export function middleTruncate(text: string, maxLength = 64): string {
  const chars = [...text];
  if (chars.length <= maxLength) {
    return text;
  }
  if (maxLength <= 1) {
    return "…";
  }
  const head = Math.ceil((maxLength - 1) / 2);
  const tail = maxLength - 1 - head;
  return `${chars.slice(0, head).join("")}…${chars.slice(chars.length - tail).join("")}`;
}

/** Local `HH:MM:SS` for rotation dividers. */
export function formatClockTime(date: Date): string {
  const pad = (value: number): string => String(value).padStart(2, "0");
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

export function formatSavedNextStartNote(currentlyRecording: JournalLevel): string {
  return `Saved — applies from the next start (currently recording ${formatLevelName(currentlyRecording)}).`;
}
