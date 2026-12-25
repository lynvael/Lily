// Pure flow-control math for the virtualized log list. Fixed row height and
// spacer offsets keep the DOM bounded while the whole file stays in memory.

export const JOURNAL_ROW_HEIGHT = 28;
export const JOURNAL_OVERSCAN_ROWS = 10;

export interface VirtualWindow {
  /** First rendered row index. */
  startIndex: number;
  /** Exclusive end row index. */
  endIndex: number;
  /** Height of the unrendered spacer above the window. */
  offsetTop: number;
  /** Height of the unrendered spacer below the window. */
  offsetBottom: number;
  /** Total scrollable height for all rows. */
  totalHeight: number;
}

export function computeVirtualWindow(
  scrollTop: number,
  viewportHeight: number,
  rowCount: number,
  rowHeight = JOURNAL_ROW_HEIGHT,
  overscan = JOURNAL_OVERSCAN_ROWS,
): VirtualWindow {
  if (!Number.isFinite(rowHeight) || rowHeight <= 0) {
    throw new Error("rowHeight must be a positive number");
  }
  const rows = Number.isFinite(rowCount) ? Math.max(0, Math.trunc(rowCount)) : 0;
  if (rows === 0) {
    return { startIndex: 0, endIndex: 0, offsetTop: 0, offsetBottom: 0, totalHeight: 0 };
  }
  const top = Number.isFinite(scrollTop) ? Math.max(0, scrollTop) : 0;
  const height = Number.isFinite(viewportHeight) ? Math.max(0, viewportHeight) : 0;
  const extra = Number.isFinite(overscan) ? Math.max(0, Math.trunc(overscan)) : 0;

  const firstVisible = Math.floor(top / rowHeight);
  const visibleCount = Math.ceil(height / rowHeight);
  const startIndex = Math.min(rows, Math.max(0, firstVisible - extra));
  const endIndex = Math.min(rows, Math.max(startIndex, firstVisible + visibleCount + extra));

  return {
    startIndex,
    endIndex,
    offsetTop: startIndex * rowHeight,
    offsetBottom: (rows - endIndex) * rowHeight,
    totalHeight: rows * rowHeight,
  };
}

/**
 * Scroll offset that brings `index` into view with the least movement; returns
 * the original scrollTop when the row is already fully visible.
 */
export function revealRowScrollTop(
  index: number,
  scrollTop: number,
  viewportHeight: number,
  rowHeight = JOURNAL_ROW_HEIGHT,
): number {
  if (!Number.isFinite(rowHeight) || rowHeight <= 0) {
    return Math.max(0, scrollTop);
  }
  const current = Number.isFinite(scrollTop) ? Math.max(0, scrollTop) : 0;
  const height = Number.isFinite(viewportHeight) ? Math.max(0, viewportHeight) : 0;
  const rowTop = Math.max(0, Math.trunc(index)) * rowHeight;
  const rowBottom = rowTop + rowHeight;
  if (rowTop < current) {
    return rowTop;
  }
  if (rowBottom > current + height) {
    return Math.max(0, rowBottom - height);
  }
  return current;
}
