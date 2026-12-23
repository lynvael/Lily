import { create } from "zustand";
import {
  getBackend,
  type Settings,
  type UpdateDefaultModelArgs,
} from "../lib/backend";
import { errorMessage } from "../lib/utils";

interface SettingsState {
  settings: Settings | null;
  loading: boolean;
  saving: boolean;
  error: string | null;
  /** Timestamp of the last successful save (for the "Saved" status). */
  lastSavedAt: number | null;

  load: () => Promise<void>;
  saveDefaultModel: (args: UpdateDefaultModelArgs) => Promise<boolean>;
  dismissError: () => void;
}

export const useSettingsStore = create<SettingsState>()((set, get) => ({
  settings: null,
  loading: false,
  saving: false,
  error: null,
  lastSavedAt: null,

  load: async () => {
    if (get().settings || get().loading) {
      return;
    }
    set({ loading: true, error: null });
    try {
      set({ settings: await getBackend().getSettings(), loading: false });
    } catch (error) {
      set({ loading: false, error: errorMessage(error) });
    }
  },

  saveDefaultModel: async (args) => {
    set({ saving: true, error: null });
    try {
      // UpdateDefaultModel returns nothing — re-read settings so normalized
      // backend values are reflected.
      await getBackend().updateDefaultModel(args);
      const settings = await getBackend().getSettings();
      set({ settings, saving: false, lastSavedAt: Date.now() });
      return true;
    } catch (error) {
      set({ saving: false, error: errorMessage(error) });
      return false;
    }
  },

  dismissError: () => set({ error: null }),
}));
