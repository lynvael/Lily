import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Loader2 } from "lucide-react";
import { ErrorNotice } from "../../../shared/ui/ErrorNotice";
import { Button } from "../../../shared/ui/button";
import { useChatStore } from "../../../entities/conversation";
import { MessageBubble } from "./MessageBubble";

// Slightly longer than the 180ms message-in animation so the class stays for the full fade.
const ENTERING_CLEAR_MS = 200;
const AUTO_SCROLL_THRESHOLD = 120;

interface SeenMessages {
  seeded: boolean;
  firstId: string | null;
  ids: Set<string>;
  entering: Set<string>;
}

function createSeen(): SeenMessages {
  return { seeded: false, firstId: null, ids: new Set(), entering: new Set() };
}

export function MessageList() {
  const messages = useChatStore((state) => state.messages);
  const loadingMessages = useChatStore((state) => state.loadingMessages);
  const historyFetching = useChatStore((state) => state.historyFetching);
  const messagesLoaded = useChatStore((state) => state.messagesLoaded);
  const historyError = useChatStore((state) => state.historyError);
  const retryLoadHistory = useChatStore((state) => state.retryLoadHistory);
  const olderCursor = useChatStore((state) => state.olderCursor);
  const newerCursor = useChatStore((state) => state.newerCursor);
  const loadingOlder = useChatStore((state) => state.loadingOlder);
  const loadingNewer = useChatStore((state) => state.loadingNewer);
  const olderError = useChatStore((state) => state.olderError);
  const newerError = useChatStore((state) => state.newerError);
  const loadOlderHistory = useChatStore((state) => state.loadOlderHistory);
  const loadNewerHistory = useChatStore((state) => state.loadNewerHistory);
  const containerRef = useRef<HTMLDivElement>(null);
  const [seen, setSeen] = useState<SeenMessages>(() => createSeen());

  let current = seen;
  if (!messagesLoaded && (current.seeded || current.ids.size > 0)) {
    current = createSeen();
    setSeen(current);
  }
  if (messagesLoaded && !current.seeded) {
    current = {
      seeded: true,
      firstId: messages[0]?.id ?? null,
      ids: new Set(messages.map((message) => message.id)),
      entering: new Set(),
    };
    setSeen(current);
  } else if (messagesLoaded) {
    const indexById = new Map(messages.map((message, index) => [message.id, index]));
    const fresh = messages.filter((message) => !current.ids.has(message.id));
    if (fresh.length > 0) {
      const freshIds = fresh.map((message) => message.id);
      const oldFirstIndex = current.firstId !== null ? indexById.get(current.firstId) : undefined;
      const enteringIds =
        oldFirstIndex === undefined
          ? freshIds
          : fresh
              .filter((message) => (indexById.get(message.id) ?? 0) >= oldFirstIndex)
              .map((message) => message.id);
      current = {
        seeded: true,
        firstId: messages[0]?.id ?? null,
        ids: new Set([...current.ids, ...freshIds]),
        entering: new Set([...current.entering, ...enteringIds]),
      };
      setSeen(current);
    } else if (current.firstId !== (messages[0]?.id ?? null)) {
      current = { ...current, firstId: messages[0]?.id ?? null };
      setSeen(current);
    }
  }
  const entering = current.entering;
  const firstId = messages[0]?.id ?? null;

  useEffect(() => {
    if (entering.size === 0) {
      return;
    }
    const timer = window.setTimeout(() => {
      setSeen((previous) => {
        if (previous.entering.size === 0) {
          return previous;
        }
        return { ...previous, entering: new Set() };
      });
    }, ENTERING_CLEAR_MS);
    return () => window.clearTimeout(timer);
  }, [entering]);

  // Preserve the reading anchor when older pages are prepended; auto-scroll the
  // live tail only while the user is near the bottom.
  const layoutRef = useRef<{ firstId: string | null; top: number; height: number } | null>(
    null,
  );
  useLayoutEffect(() => {
    const container = containerRef.current;
    if (!container) {
      return;
    }
    const previous = layoutRef.current;
    const containsPreviousFirst =
      previous?.firstId !== null &&
      previous?.firstId !== undefined &&
      messages.some((message) => message.id === previous.firstId);
    if (previous && previous.firstId !== firstId && containsPreviousFirst) {
      container.scrollTop =
        previous.top + (container.scrollHeight - previous.height);
    } else if (previous && previous.firstId !== firstId) {
      const nearBottom =
        previous.top + container.clientHeight >= previous.height - AUTO_SCROLL_THRESHOLD;
      if (nearBottom) {
        container.scrollTop = container.scrollHeight;
      }
    }
    layoutRef.current = {
      firstId,
      top: container.scrollTop,
      height: container.scrollHeight,
    };
  }, [messages, firstId]);

  const loadOlderButton = olderCursor !== "" || loadingOlder || olderError !== null;
  const loadNewerButton = newerCursor !== "" || loadingNewer || newerError !== null;

  return (
    <div
      ref={containerRef}
      className="min-h-0 flex-1 overflow-y-auto px-6 py-4"
      aria-label="Dialogue"
    >
      {loadOlderButton && messagesLoaded && !loadingMessages && (
        <div className="mb-4 flex flex-col items-center gap-2">
          {olderError !== null ? (
            <ErrorNotice
              operation="history.load"
              diagnostic={olderError}
              onRetry={() => void loadOlderHistory()}
              retrying={loadingOlder}
              className="w-full max-w-xl"
            />
          ) : (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => void loadOlderHistory()}
              disabled={loadingOlder}
              aria-busy={loadingOlder || undefined}
            >
              {loadingOlder ? (
                <>
                  <Loader2
                    className="size-3.5 animate-spin motion-reduce:animate-none"
                    aria-hidden
                  />
                  Loading older messages…
                </>
              ) : (
                "Load older messages"
              )}
            </Button>
          )}
        </div>
      )}

      {loadingMessages ? (
        <p className="py-4 text-sm text-muted-foreground" role="status">
          Loading messages…
        </p>
      ) : !messagesLoaded ? (
        <ErrorNotice
          operation="history.load"
          diagnostic={historyError ?? undefined}
          onRetry={() => void retryLoadHistory()}
          retrying={historyFetching}
          className="my-4 max-w-xl"
        />
      ) : messages.length === 0 ? (
        <p className="py-4 text-sm text-muted-foreground">
          No messages yet — write to Lily to start the dialogue.
        </p>
      ) : (
        <div className="flex flex-col gap-4" role="log" aria-label="Dialogue messages">
          {messages.map((message) => (
            <MessageBubble key={message.id} message={message} fresh={entering.has(message.id)} />
          ))}
        </div>
      )}

      {loadNewerButton && messagesLoaded && !loadingMessages && (
        <div className="mt-4 flex flex-col items-center gap-2">
          {newerError !== null ? (
            <ErrorNotice
              operation="history.load"
              diagnostic={newerError}
              onRetry={() => void loadNewerHistory()}
              retrying={loadingNewer}
              className="w-full max-w-xl"
            />
          ) : (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => void loadNewerHistory()}
              disabled={loadingNewer}
              aria-busy={loadingNewer || undefined}
            >
              {loadingNewer ? (
                <>
                  <Loader2
                    className="size-3.5 animate-spin motion-reduce:animate-none"
                    aria-hidden
                  />
                  Loading newer messages…
                </>
              ) : (
                "Load newer messages"
              )}
            </Button>
          )}
        </div>
      )}
    </div>
  );
}
