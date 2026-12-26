import { useEffect, useRef, useState } from "react";
import { Button } from "../../components/ui/button";
import { useChatStore } from "../../stores/chatStore";
import { MessageBubble } from "./MessageBubble";

// Slightly longer than the 180ms message-in animation so the class stays for the full fade.
const ENTERING_CLEAR_MS = 200;

interface SeenMessages {
  conversationKey: string;
  seeded: boolean;
  ids: Set<string>;
  entering: Set<string>;
}

function createSeen(conversationKey: string): SeenMessages {
  return { conversationKey, seeded: false, ids: new Set(), entering: new Set() };
}

export function MessageList() {
  const messages = useChatStore((state) => state.messages);
  const loadingMessages = useChatStore((state) => state.loadingMessages);
  const historyFetching = useChatStore((state) => state.historyFetching);
  const messagesLoaded = useChatStore((state) => state.messagesLoaded);
  const historyError = useChatStore((state) => state.historyError);
  const retryLoadMessages = useChatStore((state) => state.retryLoadMessages);
  const activeConversationId = useChatStore((state) => state.activeConversationId);
  const containerRef = useRef<HTMLDivElement>(null);
  const conversationKey = activeConversationId ?? "";
  const [seen, setSeen] = useState<SeenMessages>(() => createSeen(conversationKey));

  // New bubbles get the enter animation only when appended after the stored
  // history has settled; switching, loading or seeding never animates.
  let current = seen;
  if (
    current.conversationKey !== conversationKey ||
    (!messagesLoaded && (current.seeded || current.ids.size > 0))
  ) {
    current = createSeen(conversationKey);
    setSeen(current);
  }
  if (messagesLoaded && !current.seeded) {
    current = {
      conversationKey,
      seeded: true,
      ids: new Set(messages.map((message) => message.id)),
      entering: new Set(),
    };
    setSeen(current);
  } else if (messagesLoaded) {
    const fresh = messages.filter((message) => !current.ids.has(message.id));
    if (fresh.length > 0) {
      const freshIds = fresh.map((message) => message.id);
      current = {
        conversationKey,
        seeded: true,
        ids: new Set([...current.ids, ...freshIds]),
        entering: new Set([...current.entering, ...freshIds]),
      };
      setSeen(current);
    }
  }
  const entering = current.entering;

  useEffect(() => {
    if (entering.size === 0) {
      return;
    }
    const timer = window.setTimeout(() => {
      setSeen((previous) => {
        if (previous.conversationKey !== conversationKey || previous.entering.size === 0) {
          return previous;
        }
        return { ...previous, entering: new Set() };
      });
    }, ENTERING_CLEAR_MS);
    return () => window.clearTimeout(timer);
  }, [entering, conversationKey]);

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
            disabled={historyFetching}
            onClick={() => void retryLoadMessages()}
          >
            {historyFetching ? "Loading history…" : "Retry"}
          </Button>
        </div>
      ) : messages.length === 0 ? (
        <p className="py-4 text-sm text-muted-foreground">
          This conversation is empty — write the first message.
        </p>
      ) : (
        <div className="flex flex-col gap-4" role="log" aria-label="Conversation messages">
          {messages.map((message) => (
            <MessageBubble key={message.id} message={message} fresh={entering.has(message.id)} />
          ))}
        </div>
      )}
    </div>
  );
}
