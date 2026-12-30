import { getBackend } from "../lib/backend";
import { createChatStore } from "./chatStoreCore";

export type { ChatState } from "./chatStoreCore";
export { createChatStore } from "./chatStoreCore";

export const useChatStore = createChatStore(() => getBackend());
