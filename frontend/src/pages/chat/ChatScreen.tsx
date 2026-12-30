import {
  lazy,
  Suspense,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { ChartColumn } from "lucide-react";
import { cn } from "cn";
import { Button } from "../../shared/ui/button";
import { useChatStore } from "../../entities/conversation";
import { useStatsPanelStore } from "./statsPanelState";
import { Composer } from "./composer/Composer";
import { ErrorBanner } from "./timeline/ErrorBanner";
import { MessageList } from "./timeline/MessageList";
import { StatsPanelFallback } from "./StatsPanelFallback";
import { useStatsPanelLayout } from "./useStatsPanelLayout";

// The statistics panel pulls in Recharts; load it on first open (default-closed).
const StatsPanel = lazy(() =>
  import("./statistics/StatsPanel").then((module) => ({ default: module.StatsPanel })),
);

function StreamingIndicator() {
  const cancelling = useChatStore((state) => state.cancelling);
  const cancelReply = useChatStore((state) => state.cancelReply);

  return (
    <div className="flex items-center gap-3" role="status" aria-live="polite">
      <span className="flex items-center gap-2 text-sm text-muted-foreground">
        <span className="inline-flex items-center gap-1" aria-hidden>
          {[0, 1, 2].map((index) => (
            <span
              key={index}
              className="streaming-dot size-1.5 rounded-full bg-primary motion-reduce:animate-none"
              style={{ animationDelay: `${index * 0.2}s` }}
            />
          ))}
        </span>
        Lily is typing…
      </span>
      <Button
        variant="outline"
        size="sm"
        onClick={() => void cancelReply()}
        disabled={cancelling}
      >
        {cancelling ? "Stopping…" : "Stop"}
      </Button>
    </div>
  );
}

export function ChatScreen({ voiceControl }: { voiceControl: ReactNode }) {
  const streaming = useChatStore((state) => state.streamingMessageId !== null);
  const statsPanelOpen = useStatsPanelStore((state) => state.statsPanelOpen);
  const toggleStatsPanel = useStatsPanelStore((state) => state.toggleStatsPanel);
  const toggleButtonRef = useRef<HTMLButtonElement>(null);
  const statsPanelWasOpenRef = useRef(statsPanelOpen);
  const containerRef = useRef<HTMLDivElement>(null);
  const chatContentRef = useRef<HTMLDivElement>(null);
  const headerRef = useRef<HTMLElement>(null);
  const [headerHeight, setHeaderHeight] = useState(0);
  const layout = useStatsPanelLayout(containerRef, statsPanelOpen);
  const overlay = statsPanelOpen && layout.mode === "overlay";

  // The overlay panel starts below the chat header so the toggle stays visible and reachable.
  useLayoutEffect(() => {
    const header = headerRef.current;
    if (!header) {
      return;
    }
    const measure = () => {
      const next = Math.round(header.getBoundingClientRect().height);
      setHeaderHeight((previous) => (previous === next ? previous : next));
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(header);
    return () => observer.disconnect();
  }, []);

  // Closing the panel returns focus to the header toggle only when the close
  // removed the focused control; controls that stay mounted keep their focus.
  useEffect(() => {
    const wasOpen = statsPanelWasOpenRef.current;
    statsPanelWasOpenRef.current = statsPanelOpen;
    if (wasOpen && !statsPanelOpen) {
      const active = document.activeElement;
      if (active === null || active === document.body) {
        toggleButtonRef.current?.focus();
      }
    }
  }, [statsPanelOpen]);

  // When the overlay turns on, the chat body becomes inert; if focus was inside
  // it (or the browser already blurred it to <body>), move focus to the header
  // toggle so keyboard users keep a close affordance.
  const previousOverlayRef = useRef(overlay);
  useEffect(() => {
    const wasOverlay = previousOverlayRef.current;
    previousOverlayRef.current = overlay;
    if (!overlay || wasOverlay) {
      return;
    }
    const wrapper = chatContentRef.current;
    const active = document.activeElement;
    const focusInsideBody =
      active !== null &&
      ((wrapper !== null && active instanceof Node && wrapper.contains(active)) || active === document.body);
    if (focusInsideBody) {
      toggleButtonRef.current?.focus();
    }
  }, [overlay]);

  return (
    <div ref={containerRef} className="relative flex h-full min-h-0">
      <div className="flex min-w-0 flex-1 flex-col">
        <header
          ref={headerRef}
          className={cn(
            "flex items-center justify-between gap-4 border-b px-6 py-3",
            overlay && "relative z-40 bg-background",
          )}
        >
          <h1 className="min-w-0 truncate text-base font-semibold">Chat</h1>
          <div className="flex shrink-0 items-center gap-4">
            {streaming && <StreamingIndicator />}
            <Button
              ref={toggleButtonRef}
              type="button"
              variant="ghost"
              size="icon-sm"
              onClick={toggleStatsPanel}
              aria-label="Toggle dialogue statistics"
              aria-expanded={statsPanelOpen}
              aria-controls="stats-panel"
              title="Dialogue statistics"
            >
              <ChartColumn className="size-4" aria-hidden />
            </Button>
          </div>
        </header>

        <div
          ref={chatContentRef}
          inert={overlay}
          className="flex min-h-0 min-w-0 flex-1 flex-col"
        >
          <ErrorBanner />
          <MessageList />
          <Composer voiceControl={voiceControl} />
        </div>
      </div>
      {statsPanelOpen && (
        <Suspense
          fallback={<StatsPanelFallback layout={layout} overlayTop={headerHeight} />}
        >
          <StatsPanel layout={layout} overlayTop={headerHeight} />
        </Suspense>
      )}
    </div>
  );
}
