import { useEffect } from "react";
import { getBackend } from "../../lib/backend";
import { useChatStore } from "../../stores/chatStore";

/**
 * Подписка на события стрима (reply.delta/done/failed/cancelled).
 * Вызывается один раз на уровне App; отписка — при размонтировании.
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
