// Tolerant JSONL log-line parser for the Journal window. No React imports:
// pure functions so the parsing rules can be unit-tested later (Vitest).

export type JournalLevel = "debug" | "info" | "warn" | "error";

export interface JournalAttr {
  key: string;
  value: string;
}

export interface JournalRecordLine {
  kind: "record";
  /** Raw time string from the record (RFC3339Nano); empty when missing. */
  time: string;
  level: JournalLevel;
  msg: string;
  attrs: JournalAttr[];
  raw: string;
  /** Local calendar day (`YYYY-MM-DD`) of the parsed time; null when invalid. */
  dateKey: string | null;
  /** Original parsed JSON object, for the pretty-printed detail pane. */
  json: Record<string, unknown>;
}

export interface JournalRawLine {
  kind: "raw";
  raw: string;
}

export type ParsedJournalLine = JournalRecordLine | JournalRawLine;

const SKIPPED_ATTR_KEYS = new Set(["time", "level", "msg", "source"]);

function pad2(value: number): string {
  return String(value).padStart(2, "0");
}

function pad3(value: number): string {
  return String(value).padStart(3, "0");
}

/**
 * `JSON.parse` a raw log line into a record when it is a JSON object with a
 * recognized `level`; everything else (plain text, non-object, unknown level)
 * stays a raw line so no log content is ever dropped.
 */
export function parseJournalLine(raw: string): ParsedJournalLine {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { kind: "raw", raw };
  }
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
    return { kind: "raw", raw };
  }
  const json = parsed as Record<string, unknown>;
  const level = parseJournalLevel(json.level);
  if (level === null) {
    return { kind: "raw", raw };
  }

  const time = typeof json.time === "string" ? json.time : "";
  let msg = "";
  if (typeof json.msg === "string") {
    msg = json.msg;
  } else if (json.msg !== undefined && json.msg !== null) {
    msg = stringifyAttrValue(json.msg);
  }

  const attrs: JournalAttr[] = [];
  for (const key of Object.keys(json)) {
    if (SKIPPED_ATTR_KEYS.has(key)) {
      continue;
    }
    attrs.push({ key, value: stringifyAttrValue(json[key]) });
  }

  return {
    kind: "record",
    time,
    level,
    msg,
    attrs,
    raw,
    dateKey: localDateKey(time),
    json,
  };
}

export function parseJournalLevel(value: unknown): JournalLevel | null {
  if (typeof value !== "string") {
    return null;
  }
  switch (value.trim().toLowerCase()) {
    case "debug":
      return "debug";
    case "info":
      return "info";
    case "warn":
    case "warning":
      return "warn";
    case "error":
      return "error";
    default:
      return null;
  }
}

/** Compact display string for one attribute value; `null` renders as "null". */
export function stringifyAttrValue(value: unknown): string {
  if (value === null) {
    return "null";
  }
  switch (typeof value) {
    case "string":
      return value;
    case "number":
    case "boolean":
    case "bigint":
      return String(value);
    case "undefined":
      return "undefined";
    default:
      try {
        return JSON.stringify(value) ?? String(value);
      } catch {
        return String(value);
      }
  }
}

/**
 * Parse an RFC3339Nano-style timestamp. JavaScript engines may reject more
 * than three fractional digits, so nanoseconds are truncated to milliseconds
 * before parsing (display resolution is milliseconds).
 */
export function parseJournalTime(value: string): Date | null {
  const trimmed = value.trim();
  if (trimmed === "") {
    return null;
  }
  const normalized = trimmed.replace(/\.(\d{3})\d+/, ".$1");
  const date = new Date(normalized);
  if (Number.isNaN(date.getTime())) {
    return null;
  }
  return date;
}

/** Local `YYYY-MM-DD` day key for grouping/separators; null when unparsable. */
export function localDateKey(time: string): string | null {
  const date = parseJournalTime(time);
  if (!date) {
    return null;
  }
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`;
}

/** Local `HH:MM:SS.mmm` for a log timestamp; empty string when unparsable. */
export function formatRowClock(time: string): string {
  const date = parseJournalTime(time);
  if (!date) {
    return "";
  }
  return `${pad2(date.getHours())}:${pad2(date.getMinutes())}:${pad2(date.getSeconds())}.${pad3(date.getMilliseconds())}`;
}

/** Local full timestamp for the detail header; falls back to the raw string. */
export function formatDetailTime(time: string): string {
  const date = parseJournalTime(time);
  if (!date) {
    return time.trim() === "" ? "—" : time;
  }
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())} ${pad2(date.getHours())}:${pad2(date.getMinutes())}:${pad2(date.getSeconds())}.${pad3(date.getMilliseconds())}`;
}
