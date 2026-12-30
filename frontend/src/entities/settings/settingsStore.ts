import { getBackend } from "../../shared/api/backend";
import { createSettingsStore } from "./settingsStoreCore";

export type { SettingsState } from "./settingsStoreCore";
export { createSettingsStore, SETTINGS_SAVE_DEBOUNCE_MS } from "./settingsStoreCore";

export const useSettingsStore = createSettingsStore(() => getBackend());
