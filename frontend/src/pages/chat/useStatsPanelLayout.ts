import { useEffect, useLayoutEffect, useState, type RefObject } from "react";
import {
  STATS_PANEL_MAX_WIDTH,
  STATS_PANEL_MIN_CHAT_WIDTH,
  STATS_PANEL_MIN_WIDTH,
  clampStatsPanelWidth,
  useStatsPanelStore,
} from "./statsPanelState";

/** Below this available panel width the panel overlays the chat instead of shrinking further. */
const STATS_PANEL_OVERLAY_THRESHOLD = 200;

export type StatsPanelLayoutMode = "normal" | "shrink" | "overlay";

export interface StatsPanelLayout {
  mode: StatsPanelLayoutMode;
  width: number;
  minWidth: number;
  maxWidth: number;
}

/**
 * Resolves the stats panel width against the chat container:
 * - normal: container wide enough for min chat + min panel (drag clamps to 320..640 and container - 360);
 * - shrink: narrower container, panel shrinks toward available width while the chat keeps its minimum;
 * - overlay: too narrow even for a 200px panel, panel overlays the chat below the header.
 * Measured in a layout effect so the first paint already uses the right mode.
 */
export function useStatsPanelLayout(
  containerRef: RefObject<HTMLElement | null>,
  open: boolean,
): StatsPanelLayout {
  const preferred = useStatsPanelStore((state) => state.statsPanelWidth);
  const setStatsPanelWidth = useStatsPanelStore((state) => state.setStatsPanelWidth);
  const [containerWidth, setContainerWidth] = useState(0);

  useLayoutEffect(() => {
    const container = containerRef.current;
    if (!container) {
      return;
    }
    const recompute = () => {
      const next = container.clientWidth;
      // Ignore transient zero/hidden measurements.
      if (next <= 0) {
        return;
      }
      setContainerWidth((previous) => (previous === next ? previous : next));
    };
    recompute();
    const observer = new ResizeObserver(recompute);
    observer.observe(container);
    return () => observer.disconnect();
  }, [containerRef]);

  const available = containerWidth - STATS_PANEL_MIN_CHAT_WIDTH;
  const mode: StatsPanelLayoutMode =
    containerWidth <= 0 || available >= STATS_PANEL_MIN_WIDTH
      ? "normal"
      : available >= STATS_PANEL_OVERLAY_THRESHOLD
        ? "shrink"
        : "overlay";

  const maxWidth =
    containerWidth <= 0
      ? STATS_PANEL_MAX_WIDTH
      : mode === "normal"
        ? Math.max(1, Math.min(STATS_PANEL_MAX_WIDTH, Math.floor(available)))
        : mode === "shrink"
          ? Math.max(1, Math.floor(available))
          : Math.max(1, Math.min(STATS_PANEL_MAX_WIDTH, containerWidth));
  const width = Math.max(1, Math.min(clampStatsPanelWidth(preferred), maxWidth));
  const minWidth = Math.min(STATS_PANEL_MIN_WIDTH, maxWidth);

  // Only tighten the stored preference while the panel is open (a closed panel
  // must not rewrite the user's width when the window shrinks), and only in
  // normal mode with a real measurement and positive available width.
  useEffect(() => {
    if (!open || containerWidth <= 0 || mode !== "normal" || available <= 0) {
      return;
    }
    if (preferred > maxWidth) {
      setStatsPanelWidth(maxWidth);
    }
  }, [available, containerWidth, maxWidth, mode, open, preferred, setStatsPanelWidth]);

  return { mode, width, minWidth, maxWidth };
}
