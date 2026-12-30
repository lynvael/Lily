import { getBackend } from "../../shared/api/backend";
import { createToolsStore } from "./toolsStoreCore";

export type { ToolsBackend, ToolsState } from "./toolsStoreCore";
export { createToolsStore } from "./toolsStoreCore";

export const useToolsStore = createToolsStore(() => getBackend());
