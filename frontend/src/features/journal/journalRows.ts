// Pure display-row builder: filters loaded log lines by level/search and
// inserts non-selectable day separators and rotation dividers.

import {
  matchesSearch,
  passesShowFilter,
  type JournalShowFilter,
} from "./journalFormat";
import type { ParsedJournalLine } from "./journalParse";

export interface JournalLineItem {
  kind: "line";
  id: number;
  line: ParsedJournalLine;
}

export interface JournalRotationItem {
  kind: "rotation";
  id: number;
  /** Local `HH:MM:SS` when the rotation was observed. */
  timeLabel: string;
}

export type JournalItem = JournalLineItem | JournalRotationItem;

export type JournalDisplayRow =
  | {
      kind: "line";
      key: string;
      itemId: number;
      line: ParsedJournalLine;
      /** 1-based position among rendered selectable rows (aria-posinset). */
      optionIndex: number;
    }
  | { kind: "day"; key: string; dateKey: string }
  | { kind: "rotation"; key: string; itemId: number; timeLabel: string };

export interface JournalRowsResult {
  rows: JournalDisplayRow[];
  /** Number of selectable line rows after filters (aria-setsize). */
  selectableCount: number;
  /** Shown line rows (same as selectableCount; kept for footer clarity). */
  shownLineCount: number;
  /** All loaded line items regardless of filters. */
  totalLineCount: number;
}

export function countLineItems(items: JournalItem[]): number {
  let count = 0;
  for (const item of items) {
    if (item.kind === "line") {
      count += 1;
    }
  }
  return count;
}

export function buildJournalRows(
  items: JournalItem[],
  show: JournalShowFilter,
  query: string,
): JournalRowsResult {
  const normalizedQuery = query.trim().toLowerCase();
  const totalLineCount = countLineItems(items);

  const filtered: JournalItem[] = [];
  const dates = new Set<string>();

  for (const item of items) {
    if (item.kind === "rotation") {
      filtered.push(item);
      continue;
    }
    if (!passesShowFilter(item.line, show)) {
      continue;
    }
    if (!matchesSearch(item.line, normalizedQuery)) {
      continue;
    }
    if (item.line.kind === "record" && item.line.dateKey) {
      dates.add(item.line.dateKey);
    }
    filtered.push(item);
  }

  const multiDay = dates.size > 1;
  const rows: JournalDisplayRow[] = [];
  let lastDateKey: string | null = null;
  let selectableCount = 0;

  for (const item of filtered) {
    if (item.kind === "rotation") {
      rows.push({
        kind: "rotation",
        key: `rotation:${item.id}`,
        itemId: item.id,
        timeLabel: item.timeLabel,
      });
      continue;
    }
    const line = item.line;
    if (multiDay && line.kind === "record" && line.dateKey && line.dateKey !== lastDateKey) {
      lastDateKey = line.dateKey;
      rows.push({
        kind: "day",
        key: `day:${line.dateKey}:${item.id}`,
        dateKey: line.dateKey,
      });
    }
    selectableCount += 1;
    rows.push({
      kind: "line",
      key: `line:${item.id}`,
      itemId: item.id,
      line,
      optionIndex: selectableCount,
    });
  }

  return {
    rows,
    selectableCount,
    shownLineCount: selectableCount,
    totalLineCount,
  };
}
