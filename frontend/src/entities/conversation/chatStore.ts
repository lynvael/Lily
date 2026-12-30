import { getBackend } from "../../shared/api/backend";
import { createChatStore } from "./chatStoreCore";

export type { ChatState } from "./chatStoreCore";
export { createChatStore } from "./chatStoreCore";

export const useChatStore = createChatStore(() => getBackend());
