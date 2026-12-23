import { useEffect, useRef } from "react";
import { useChatStore } from "../../stores/chatStore";
import { MessageBubble } from "./MessageBubble";

export function MessageList() {
  const messages = useChatStore((state) => state.messages);
  const loadingMessages = useChatStore((state) => state.loadingMessages);
  const activeConversationId = useChatStore((state) => state.activeConversationId);
  const containerRef = useRef<HTMLDivElement>(null);

  // Автопрокрутка, только если пользователь не отскроллил вверх.
  useEffect(() => {
    const container = containerRef.current;
    if (!container) {
      return;
    }
    const distanceToBottom = container.scrollHeight - container.scrollTop - container.clientHeight;
    if (distanceToBottom < 120) {
      container.scrollTop = container.scrollHeight;
    }
  }, [messages]);

  if (!activeConversationId) {
    return (
      <div className="flex flex-1 items-center justify-center p-8 text-center">
        <p className="max-w-sm text-sm text-muted-foreground">
          Выберите диалог слева или создайте новый — и начните общение с Lily.
        </p>
      </div>
    );
  }

  return (
    <div ref={containerRef} className="min-h-0 flex-1 overflow-y-auto px-6 py-4">
      {loadingMessages ? (
        <p className="py-4 text-sm text-muted-foreground">Загрузка сообщений…</p>
      ) : messages.length === 0 ? (
        <p className="py-4 text-sm text-muted-foreground">
          Диалог пуст — напишите первое сообщение.
        </p>
      ) : (
        <div className="flex flex-col gap-4" role="log" aria-label="Сообщения диалога">
          {messages.map((message) => (
            <MessageBubble key={message.id} message={message} />
          ))}
        </div>
      )}
    </div>
  );
}
