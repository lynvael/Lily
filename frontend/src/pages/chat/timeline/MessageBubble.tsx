import { memo, useMemo } from "react";
import type { Message } from "../../../shared/api/backend";
import { cn } from "cn";
import { ErrorNotice } from "../../../shared/ui/ErrorNotice";
import { useChatStore } from "../../../entities/conversation";
import { useProfilesStore } from "../../../entities/profile";
import { buildMessageActivityView } from "./activityView";
import { CopyMessageButton } from "./CopyMessageButton";
import { MarkdownMessage } from "./MarkdownMessage";
import { closeOpenFence } from "./markdownStream";
import { MessageStats } from "../MessageStats";
import { ReplyActivity } from "./ReplyActivity";
import { collectSoundTags, hideSoundTags } from "../soundTags";
import { useThrottledValue } from "./useThrottledValue";

const STREAM_MARKDOWN_THROTTLE_MS = 50;

function TypingDots() {
  return (
    <span className="inline-flex items-center gap-1" aria-label="Typing">
      {[0, 1, 2].map((index) => (
        <span
          key={index}
          className="streaming-dot size-1.5 rounded-full bg-current motion-reduce:animate-none"
          style={{ animationDelay: `${index * 0.2}s` }}
        />
      ))}
    </span>
  );
}

export const MessageBubble = memo(function MessageBubble({
  message,
  fresh = false,
}: {
  message: Message;
  fresh?: boolean;
}) {
  const isUser = message.role === "user";
  const isAssistant = message.role === "assistant";
  const isStreaming = message.status === "streaming" || message.status === "pending";
  const streaming = message.status === "streaming";
  const profilesSnapshot = useProfilesStore((state) => state.snapshot);
  const soundTags = useMemo(() => collectSoundTags(profilesSnapshot), [profilesSnapshot]);
  const replyFailureDiagnostic = useChatStore(
    (state) => state.replyFailures[message.id],
  );

  const activityView = useMemo(
    () => (isAssistant ? buildMessageActivityView(message) : null),
    [isAssistant, message],
  );
  const rawDisplayText = activityView?.displayText ?? message.content;

  // Sound tags stay in stored content and history; they are hidden only here.
  const displayContent = useMemo(() => {
    if (!isAssistant) {
      return rawDisplayText;
    }
    const filtered = hideSoundTags(rawDisplayText, { tags: soundTags, streaming });
    if (!streaming && filtered.trim() === "" && rawDisplayText.trim() !== "") {
      return rawDisplayText;
    }
    return filtered;
  }, [isAssistant, rawDisplayText, streaming, soundTags]);

  // Throttle the streaming markdown source so tokens do not re-parse per delta.
  const throttledContent = useThrottledValue(displayContent, STREAM_MARKDOWN_THROTTLE_MS);
  const assistantContent = streaming ? throttledContent : displayContent;
  const markdownSource = streaming ? closeOpenFence(assistantContent) : assistantContent;
  const isEmpty = displayContent.length === 0;
  const activityVisible = activityView?.activityVisible === true;
  const showBubble = isUser || !isEmpty || (isStreaming && !activityVisible);
  const stats = message.stats ?? null;
  const showStats =
    isAssistant &&
    stats != null &&
    (message.status === "completed" ||
      message.status === "failed" ||
      message.status === "cancelled");

  return (
    <div
      className={cn(
        "group/msg flex flex-col gap-1",
        isUser ? "items-end" : "items-start",
        fresh && "motion-safe:animate-message-in",
      )}
    >
      <span className="px-1 text-xs text-muted-foreground">{isUser ? "You" : "Lily"}</span>

      {isAssistant && activityView !== null && activityVisible && (
        <ReplyActivity model={activityView.model} />
      )}

      {showBubble && (
        <div
          className={cn(
            "max-w-[85%] rounded-2xl px-4 py-2.5 text-sm leading-relaxed break-words",
            !isAssistant && "whitespace-pre-wrap",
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
              {isAssistant ? <MarkdownMessage content={markdownSource} /> : displayContent}
              {isStreaming && !isEmpty && (
                <span className="mt-1 inline-flex align-baseline">
                  <TypingDots />
                </span>
              )}
            </>
          )}
        </div>
      )}

      {message.status === "failed" && (
        <ErrorNotice
          operation="reply.generate"
          diagnostic={replyFailureDiagnostic}
          role="none"
          className="max-w-[85%]"
        />
      )}
      {message.status === "cancelled" && (
        <span className="px-1 text-xs text-muted-foreground">Generation stopped.</span>
      )}
      {displayContent !== "" && (
        <div className={cn("flex px-1", isUser && "justify-end")}>
          <CopyMessageButton text={displayContent} />
        </div>
      )}
      {showStats && stats && <MessageStats stats={stats} />}
    </div>
  );
});
