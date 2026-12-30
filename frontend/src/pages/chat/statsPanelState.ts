import { create } from "zustand";

/** Scope selector value for the Overall view (all other values are profile keys). */
export const STATS_OVERALL_SELECTION = "overall";

/** Right stats panel width bounds and default (px, session-only). */
export const STATS_PANEL_MIN_WIDTH = 320;
export const STATS_PANEL_DEFAULT_WIDTH = 360;
export const STATS_PANEL_MAX_WIDTH = 640;
/** The chat column keeps at least this much width while the panel is resized. */
export const STATS_PANEL_MIN_CHAT_WIDTH = 360;

export function clampStatsPanelWidth(width: number): number {
  if (!Number.isFinite(width)) {
    return STATS_PANEL_DEFAULT_WIDTH;
  }
  return Math.round(Math.min(STATS_PANEL_MAX_WIDTH, Math.max(STATS_PANEL_MIN_WIDTH, width)));
}

interface StatsPanelState {
  /** Right dialogue-statistics panel; session-only (collapsed on every start, not persisted). */
  statsPanelOpen: boolean;
  /** Overall or a profile scope key of the statistics panel. */
  statsPanelSelection: string;
  /** Statistics panel width in px; session-only (not persisted). */
  statsPanelWidth: number;
  /** Opens the panel; the default (or explicit "overall") selects Overall. */
  openStatsPanel: (selection?: string) => void;
  closeStatsPanel: () => void;
  toggleStatsPanel: () => void;
  setStatsPanelSelection: (selection: string) => void;
  setStatsPanelWidth: (width: number) => void;
}

export const useStatsPanelStore = create<StatsPanelState>()((set) => ({
  statsPanelOpen: false,
  statsPanelSelection: STATS_OVERALL_SELECTION,
  statsPanelWidth: STATS_PANEL_DEFAULT_WIDTH,
  openStatsPanel: (selection = STATS_OVERALL_SELECTION) =>
    set({ statsPanelOpen: true, statsPanelSelection: selection }),
  closeStatsPanel: () => set({ statsPanelOpen: false }),
  toggleStatsPanel: () => set((state) => ({ statsPanelOpen: !state.statsPanelOpen })),
  setStatsPanelSelection: (selection) => set({ statsPanelSelection: selection }),
  setStatsPanelWidth: (width) => set({ statsPanelWidth: clampStatsPanelWidth(width) }),
}));
