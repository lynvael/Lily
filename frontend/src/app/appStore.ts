import { create } from "zustand";

export type Screen = "chat" | "settings";
export type Theme = "dark" | "light";

export const THEME_STORAGE_KEY = "lily.theme";

function themeStorage(): Storage | null {
  try {
    return typeof window === "undefined" ? null : window.localStorage;
  } catch {
    return null;
  }
}

export function initialTheme(): Theme {
  try {
    return themeStorage()?.getItem(THEME_STORAGE_KEY) === "light" ? "light" : "dark";
  } catch {
    return "dark";
  }
}

interface AppState {
  screen: Screen;
  theme: Theme;
  setScreen: (screen: Screen) => void;
  setTheme: (theme: Theme) => void;
}

export const useAppStore = create<AppState>()((set) => ({
  screen: "chat",
  theme: initialTheme(),
  setScreen: (screen) => set({ screen }),
  setTheme: (theme) => {
    try {
      themeStorage()?.setItem(THEME_STORAGE_KEY, theme);
    } catch {
      // Private mode etc.: the theme is applied but not persisted.
    }
    set({ theme });
  },
}));
