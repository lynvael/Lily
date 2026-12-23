import type { Message } from "../../lib/backend";
import { cn } from "cn";

function TypingDots() {
  return (
    <span className="inline-flex items-center gap-1" aria-label="Печатает">
      {[0, 1, 2].map((index) => (
        <span
          key={index}
          className="streaming-dot size-1.5 rounded-full bg-current"
          style={{ animationDelay: `${index * 0.2}s` }}
        />
      ))}
    </span>
  );
}

export function MessageBubble({ message }: { message: Message }) {
  const isUser = message.role === "user";
  const isStreaming = message.status === "streaming" || message.status === "pending";
  const isEmpty = message.content.length === 0;

  return (
    <div className={cn("flex flex-col gap-1", isUser ? "items-end" : "items-start")}>
      <span className="px-1 text-xs text-muted-foreground">{isUser ? "Вы" : "Lily"}</span>

      <div
        className={cn(
          "max-w-[85%] rounded-2xl px-4 py-2.5 text-sm leading-relaxed break-words whitespace-pre-wrap",
          isUser
            ? "rounded-br-sm bg-primary text-primary-foreground"
            : "rounded-bl-sm bg-muted text-foreground",
          message.status === "failed" && "border border-destructive/50 bg-destructive/10",
        )}
      >
        {isEmpty && isStreaming ? (
          <TypingDots />
        ) : (
          <>
            {message.content}
            {isStreaming && !isEmpty && (
              <span className="ml-1 inline-block align-baseline">
                <TypingDots />
              </span>
            )}
          </>
        )}
      </div>

      {message.status === "failed" && (
        <span className="px-1 text-xs text-destructive">
          Генерация не удалась — попробуйте ещё раз.
        </span>
      )}
      {message.status === "cancelled" && (
        <span className="px-1 text-xs text-muted-foreground">Генерация остановлена.</span>
      )}
    </div>
  );
}
