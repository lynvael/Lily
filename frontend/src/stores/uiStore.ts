import { create } from "zustand";

export type Screen = "chat" | "settings";
export type Theme = "dark" | "light";

const THEME_STORAGE_KEY = "lily.theme";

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
  setScreen: (screen: Screen) => void;
  setTheme: (theme: Theme) => void;
}

export const useUiStore = create<UiState>()((set) => ({
  screen: "chat",
  theme: initialTheme(),
  setScreen: (screen) => set({ screen }),
  setTheme: (theme) => {
    try {
      localStorage.setItem(THEME_STORAGE_KEY, theme);
    } catch {
      // Private mode etc.: the theme is applied but not persisted.
    }
    set({ theme });
  },
}));
