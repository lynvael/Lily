import { Button } from "../../components/ui/button";
import { useChatStore } from "../../stores/chatStore";
import { VoiceIndicator } from "../voice";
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
        Lily is typing…
      </span>
      <Button
        variant="outline"
        size="sm"
        onClick={() => void cancelGeneration()}
        disabled={cancelling}
      >
        {cancelling ? "Stopping…" : "Stop"}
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
        <h1 className="min-w-0 truncate text-base font-semibold">
          {activeTitle ?? "Chat"}
        </h1>
        <div className="flex shrink-0 items-center gap-4">
          <VoiceIndicator />
          {streaming && <StreamingIndicator />}
        </div>
      </header>

      <ErrorBanner />
      <MessageList />
      <Composer />
    </div>
  );
}
