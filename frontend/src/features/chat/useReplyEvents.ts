import { useEffect } from "react";
import { getBackend } from "../../lib/backend";
import { useChatStore } from "../../stores/chatStore";

/**
 * Subscribes to stream events (reply.delta/done/failed/cancelled).
 * Called once at App level; unsubscribes on unmount.
 */
export function useReplyEvents(): void {
  useEffect(
    () =>
      getBackend().onReplyEvent((event) => {
        useChatStore.getState().applyReplyEvent(event);
      }),
    [],
  );
}
