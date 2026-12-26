import { useEffect, useRef } from "react";
import { Button } from "../../components/ui/button";
import { useChatStore } from "../../stores/chatStore";
import { MessageBubble } from "./MessageBubble";

export function MessageList() {
  const messages = useChatStore((state) => state.messages);
  const loadingMessages = useChatStore((state) => state.loadingMessages);
  const messagesLoaded = useChatStore((state) => state.messagesLoaded);
  const historyError = useChatStore((state) => state.historyError);
  const retryLoadMessages = useChatStore((state) => state.retryLoadMessages);
  const activeConversationId = useChatStore((state) => state.activeConversationId);
  const containerRef = useRef<HTMLDivElement>(null);

  // Auto-scroll only if the user has not scrolled up.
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
          Select a conversation on the left or create a new one — then start chatting with Lily.
        </p>
      </div>
    );
  }

  return (
    <div ref={containerRef} className="min-h-0 flex-1 overflow-y-auto px-6 py-4">
      {loadingMessages ? (
        <p className="py-4 text-sm text-muted-foreground">Loading messages…</p>
      ) : !messagesLoaded ? (
        <div className="flex flex-col items-start gap-2 py-4">
          <p role="alert" className="text-sm break-words text-destructive">
            {historyError ?? "Could not load this conversation."}
          </p>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void retryLoadMessages()}
          >
            Retry
          </Button>
        </div>
      ) : messages.length === 0 ? (
        <p className="py-4 text-sm text-muted-foreground">
          This conversation is empty — write the first message.
        </p>
      ) : (
        <div className="flex flex-col gap-4" role="log" aria-label="Conversation messages">
          {messages.map((message) => (
            <MessageBubble key={message.id} message={message} />
          ))}
        </div>
      )}
    </div>
  );
}
