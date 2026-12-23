import { Button } from "../../components/ui/button";
import { useChatStore } from "../../stores/chatStore";
import { Composer } from "./Composer";
import { ErrorBanner } from "./ErrorBanner";
import { MessageList } from "./MessageList";

function StreamingIndicator() {
  const cancelling = useChatStore((state) => state.cancelling);
  const cancelGeneration = useChatStore((state) => state.cancelGeneration);

  return (
    <div className="flex items-center gap-3" role="status" aria-live="polite">
      <span className="flex items-center gap-2 text-sm text-muted-foreground">
        <span className="inline-flex items-center gap-1" aria-hidden>
          {[0, 1, 2].map((index) => (
            <span
              key={index}
              className="streaming-dot size-1.5 rounded-full bg-primary"
              style={{ animationDelay: `${index * 0.2}s` }}
            />
          ))}
        </span>
        Lily печатает…
      </span>
      <Button
        variant="outline"
        size="sm"
        onClick={() => void cancelGeneration()}
        disabled={cancelling}
      >
        {cancelling ? "Останавливаю…" : "Остановить"}
      </Button>
    </div>
  );
}

export function ChatScreen() {
  const activeTitle = useChatStore((state) =>
    state.conversations.find((conversation) => conversation.id === state.activeConversationId)
      ?.title,
  );
  const streaming = useChatStore((state) => state.streamingMessageId !== null);

  return (
    <div className="flex h-full flex-col">
      <header className="flex items-center justify-between gap-4 border-b px-6 py-3">
        <h1 className="truncate text-base font-semibold">
          {activeTitle ?? "Чат"}
        </h1>
        {streaming && <StreamingIndicator />}
      </header>

      <ErrorBanner />
      <MessageList />
      <Composer />
    </div>
  );
}
