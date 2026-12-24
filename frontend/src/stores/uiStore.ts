import { create } from "zustand";

export type Screen = "chat" | "settings";
export type Theme = "dark" | "light";

const THEME_STORAGE_KEY = "lily.theme";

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

function initialTheme(): Theme {
  try {
    return localStorage.getItem(THEME_STORAGE_KEY) === "light" ? "light" : "dark";
  } catch {
    return "dark";
  }
}

interface UiState {
  screen: Screen;
  theme: Theme;
  /** Right dialogue-statistics panel; session-only (collapsed on every start, not persisted). */
  statsPanelOpen: boolean;
  /** Overall or a profile scope key of the statistics panel. */
  statsPanelSelection: string;
  /** Statistics panel width in px; session-only (not persisted). */
  statsPanelWidth: number;
  setScreen: (screen: Screen) => void;
  setTheme: (theme: Theme) => void;
  /** Opens the panel; the default (or explicit "overall") selects Overall. */
  openStatsPanel: (selection?: string) => void;
  closeStatsPanel: () => void;
  toggleStatsPanel: () => void;
  setStatsPanelSelection: (selection: string) => void;
  setStatsPanelWidth: (width: number) => void;
}

export const useUiStore = create<UiState>()((set) => ({
  screen: "chat",
  theme: initialTheme(),
  statsPanelOpen: false,
  statsPanelSelection: STATS_OVERALL_SELECTION,
  statsPanelWidth: STATS_PANEL_DEFAULT_WIDTH,
  setScreen: (screen) => set({ screen }),
  setTheme: (theme) => {
    try {
      localStorage.setItem(THEME_STORAGE_KEY, theme);
    } catch {
      // Private mode etc.: the theme is applied but not persisted.
    }
    set({ theme });
  },
  openStatsPanel: (selection = STATS_OVERALL_SELECTION) =>
    set({ statsPanelOpen: true, statsPanelSelection: selection }),
  closeStatsPanel: () => set({ statsPanelOpen: false }),
  toggleStatsPanel: () => set((state) => ({ statsPanelOpen: !state.statsPanelOpen })),
  setStatsPanelSelection: (selection) => set({ statsPanelSelection: selection }),
  setStatsPanelWidth: (width) => set({ statsPanelWidth: clampStatsPanelWidth(width) }),
}));
