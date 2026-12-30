import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Loader2 } from "lucide-react";
import { ErrorNotice } from "../../../shared/ui/ErrorNotice";
import { Button } from "../../../shared/ui/button";
import { useChatStore } from "../../../entities/conversation";
import { MessageBubble } from "./MessageBubble";
import {
  applyScroll,
  createFollowState,
  maxScrollTop,
  planContentLayout,
  planGrowthFollow,
  type FollowState,
  type LayoutSnapshot,
  type LayoutUpdate,
  type ScrollAction,
  type ScrollMetrics,
} from "./scrollFollow";

// Slightly longer than the 180ms message-in animation so the class stays for the full fade.
const ENTERING_CLEAR_MS = 200;

interface SeenMessages {
  seeded: boolean;
  firstId: string | null;
  ids: Set<string>;
  entering: Set<string>;
}

function createSeen(): SeenMessages {
  return { seeded: false, firstId: null, ids: new Set(), entering: new Set() };
}

function readScrollMetrics(container: HTMLElement): ScrollMetrics {
  return {
    top: container.scrollTop,
    height: container.scrollHeight,
    viewport: container.clientHeight,
  };
}

function prefersReducedMotion(): boolean {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

function applyScrollAction(container: HTMLElement, action: ScrollAction): void {
  if (action.kind === "none") {
    return;
  }
  if (action.kind === "jump") {
    container.scrollTop = action.top;
    return;
  }
  container.scrollTo({ top: action.top, behavior: "smooth" });
}

function commitScrollPlan(container: HTMLElement, plan: LayoutUpdate): FollowState {
  applyScrollAction(container, plan.action);
  if (plan.action.kind === "jump") {
    const metrics = readScrollMetrics(container);
    return {
      ...plan.state,
      lastTop: metrics.top,
      lastHeight: metrics.height,
      lastMaxTop: maxScrollTop(metrics),
    };
  }
  return plan.state;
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
  const contentRef = useRef<HTMLDivElement>(null);
  const followRef = useRef<FollowState>(
    createFollowState({ top: 0, height: 0, viewport: 0 }),
  );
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
  const lastId = messages[messages.length - 1]?.id ?? null;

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

  // Preserve the reading anchor when older pages are prepended; follow the
  // live tail while the user is stuck to the bottom.
  const layoutRef = useRef<LayoutSnapshot | null>(null);
  useLayoutEffect(() => {
    const container = containerRef.current;
    if (!container) {
      return;
    }
    const previous = layoutRef.current;
    const containsPreviousFirst =
      previous !== null &&
      previous.firstId !== null &&
      messages.some((message) => message.id === previous.firstId);
    const plan = planContentLayout({
      previous,
      firstId,
      lastId,
      loaded: messagesLoaded,
      containsPreviousFirst,
      metrics: readScrollMetrics(container),
      state: followRef.current,
      reduceMotion: prefersReducedMotion(),
    });
    followRef.current = commitScrollPlan(container, plan);
    layoutRef.current = {
      firstId,
      lastId,
      loaded: messagesLoaded,
      top: container.scrollTop,
      height: container.scrollHeight,
    };
  }, [messages, firstId, lastId, messagesLoaded]);

  useEffect(() => {
    const container = containerRef.current;
    const content = contentRef.current;
    if (!container || !content) {
      return;
    }
    const observer = new ResizeObserver(() => {
      const plan = planGrowthFollow(
        followRef.current,
        readScrollMetrics(container),
        prefersReducedMotion(),
      );
      followRef.current = commitScrollPlan(container, plan);
      if (layoutRef.current !== null) {
        layoutRef.current = {
          ...layoutRef.current,
          top: container.scrollTop,
          height: container.scrollHeight,
        };
      }
    });
    observer.observe(content);
    observer.observe(container);
    return () => observer.disconnect();
  }, []);

  const handleScroll = (): void => {
    const container = containerRef.current;
    if (!container) {
      return;
    }
    const metrics = readScrollMetrics(container);
    const update = applyScroll(followRef.current, metrics);
    followRef.current = update.state;
    if (update.abortSmooth) {
      // Assignment cancels the browser's smooth scroll so it stops fighting the user.
      container.scrollTop = metrics.top;
    }
    if (layoutRef.current !== null) {
      layoutRef.current = { ...layoutRef.current, top: metrics.top };
    }
  };

  const loadOlderButton = olderCursor !== "" || loadingOlder || olderError !== null;
  const loadNewerButton = newerCursor !== "" || loadingNewer || newerError !== null;

  return (
    <div
      ref={containerRef}
      onScroll={handleScroll}
      className="min-h-0 flex-1 overflow-y-auto px-6 py-4"
      aria-label="Dialogue"
    >
      <div ref={contentRef}>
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
    </div>
  );
}
