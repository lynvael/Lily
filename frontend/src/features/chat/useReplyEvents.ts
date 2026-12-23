import { useEffect } from "react";
import { getBackend } from "../../lib/backend";
import { useChatStore } from "../../stores/chatStore";

/**
 * Subscribes to stream events (reply.delta/done/failed/cancelled) and
 * conversation.created. Called once at App level; unsubscribes on unmount.
 */
export function useReplyEvents(): void {
  useEffect(() => {
    const backend = getBackend();
    const offReply = backend.onReplyEvent((event) => {
      useChatStore.getState().applyReplyEvent(event);
    });
    const offCreated = backend.onConversationCreated((event) => {
      void useChatStore.getState().handleConversationCreated(event);
    });

    return () => {
      offReply();
      offCreated();
    };
  }, []);
}
