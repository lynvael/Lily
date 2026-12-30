import { useEffect } from "react";
import { getBackend } from "../shared/api/backend";
import { useChatStore } from "../entities/conversation";

/**
 * Subscribes to stream events (reply.started/delta/reasoning/tool/activity/
 * done/failed/cancelled). Called once at App level; unsubscribes on unmount.
 */
export function useReplyEvents(): void {
  useEffect(() => {
    const backend = getBackend();
    const offReply = backend.onReplyEvent((event) => {
      useChatStore.getState().applyReplyEvent(event);
    });
    return () => {
      offReply();
    };
  }, []);
}
