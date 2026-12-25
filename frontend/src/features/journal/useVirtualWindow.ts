import { useLayoutEffect, useMemo, useState } from "react";
import {
  computeVirtualWindow,
  JOURNAL_OVERSCAN_ROWS,
  JOURNAL_ROW_HEIGHT,
  type VirtualWindow,
} from "./journalVirtual";

interface ScrollMetrics {
  scrollTop: number;
  viewportHeight: number;
}

/**
 * Tracks the scroll container and returns the rendered row window (fixed row
 * height, ~10 rows overscan). Pass the mounted element (state-backed ref) so
 * listeners attach when the list appears and detach when it unmounts.
 */
export function useVirtualWindow(
  rowCount: number,
  element: HTMLElement | null,
  rowHeight = JOURNAL_ROW_HEIGHT,
  overscan = JOURNAL_OVERSCAN_ROWS,
): VirtualWindow {
  const [metrics, setMetrics] = useState<ScrollMetrics>({ scrollTop: 0, viewportHeight: 0 });

  useLayoutEffect(() => {
    if (!element) {
      return;
    }
    const read = (): void => {
      setMetrics((previous) => {
        const next = { scrollTop: element.scrollTop, viewportHeight: element.clientHeight };
        return previous.scrollTop === next.scrollTop &&
          previous.viewportHeight === next.viewportHeight
          ? previous
          : next;
      });
    };
    read();
    element.addEventListener("scroll", read, { passive: true });
    const observer = new ResizeObserver(read);
    observer.observe(element);
    return () => {
      element.removeEventListener("scroll", read);
      observer.disconnect();
    };
  }, [element]);

  return useMemo(
    () => computeVirtualWindow(metrics.scrollTop, metrics.viewportHeight, rowCount, rowHeight, overscan),
    [metrics.scrollTop, metrics.viewportHeight, rowCount, rowHeight, overscan],
  );
}
