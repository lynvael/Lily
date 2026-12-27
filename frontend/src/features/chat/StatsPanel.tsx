import { useEffect, useRef, useState, type ReactNode } from "react";
import { ChartColumn, Loader2, X } from "lucide-react";
import { cn } from "cn";
import { ErrorNotice } from "../../components/common/ErrorNotice";
import { Button } from "../../components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "../../components/ui/select";
import { getBackend, type DialogueMessages, type DialogueUsage } from "../../lib/backend";
import { useChatStore } from "../../stores/chatStore";
import {
  STATS_OVERALL_SELECTION,
  STATS_PANEL_DEFAULT_WIDTH,
  useUiStore,
} from "../../stores/uiStore";
import { OverallView } from "./StatsOverallView";
import { ProfileView } from "./StatsProfileView";
import { StatsResizeHandle } from "./StatsResizeHandle";
import { formatModelRef, hasDialogueUsage, profileKey } from "./statsFormat";
import type { StatsPanelLayout } from "./useStatsPanelLayout";
import { useStatsResource } from "./useStatsResource";

const REFRESH_DEBOUNCE_MS = 500;

const fetchDialogueUsage = (conversationId: string) =>
  getBackend().getDialogueUsage(conversationId);
const fetchDialogueMessages = (conversationId: string) =>
  getBackend().getDialogueMessages(conversationId);

export function StatsPanel({
  layout,
  overlayTop = 0,
}: {
  layout: StatsPanelLayout;
  overlayTop?: number;
}) {
  const activeConversationId = useChatStore((state) => state.activeConversationId);
  const context = useChatStore((state) => state.context);
  const selection = useUiStore((state) => state.statsPanelSelection);
  const setSelection = useUiStore((state) => state.setStatsPanelSelection);
  const closeStatsPanel = useUiStore((state) => state.closeStatsPanel);
  const setStatsPanelWidth = useUiStore((state) => state.setStatsPanelWidth);

  const {
    data: usage,
    loading,
    error,
    load: loadUsage,
    invalidate: invalidateUsage,
  } = useStatsResource<DialogueUsage>(activeConversationId !== null, fetchDialogueUsage);
  const {
    data: messages,
    loading: messagesLoading,
    error: messagesError,
    load: loadMessages,
    invalidate: invalidateMessages,
  } = useStatsResource<DialogueMessages>(activeConversationId !== null, fetchDialogueMessages);
  const debounceRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const scopeTriggerRef = useRef<HTMLButtonElement>(null);
  const [autoFocusProfileBack, setAutoFocusProfileBack] = useState(false);
  const [retryingSummary, setRetryingSummary] = useState<string | null>(null);

  const summaryDiagnostic = error ?? (loading ? retryingSummary : null);
  const summaryRetrying = retryingSummary !== null && loading;
  const retrySummary = (): void => {
    if (error !== null) {
      setRetryingSummary(error);
    }
    void loadUsage(activeConversationId).finally(() => {
      setRetryingSummary(null);
    });
  };

  // Load on open and whenever the active conversation changes (the panel is
  // remounted per conversation by ChatScreen, so local state starts empty).
  useEffect(() => {
    const timer = setTimeout(() => {
      void loadUsage(activeConversationId);
      void loadMessages(activeConversationId);
    }, 0);
    return () => {
      clearTimeout(timer);
      invalidateUsage();
      invalidateMessages();
    };
  }, [activeConversationId, loadUsage, loadMessages, invalidateUsage, invalidateMessages]);

  // Refresh (debounced) while open on terminal reply events and when voice
  // calls finish (voice.state transitions to listening/idle).
  useEffect(() => {
    const backend = getBackend();

    const scheduleRefresh = (): void => {
      if (!activeConversationId) {
        return;
      }
      if (debounceRef.current !== null) {
        clearTimeout(debounceRef.current);
      }
      debounceRef.current = setTimeout(() => {
        debounceRef.current = null;
        void loadUsage(activeConversationId);
        void loadMessages(activeConversationId);
      }, REFRESH_DEBOUNCE_MS);
    };

    const offReply = backend.onReplyEvent((event) => {
      if (event.conversationId !== activeConversationId) {
        return;
      }
      if (event.kind === "done" || event.kind === "failed" || event.kind === "cancelled") {
        scheduleRefresh();
      }
    });

    let previousVoiceState: string | null = null;
    const offVoice = backend.onVoiceState((event) => {
      const previous = previousVoiceState;
      previousVoiceState = event.state;
      if (event.state !== "listening" && event.state !== "idle") {
        return;
      }
      if (previous === null || previous === event.state) {
        return;
      }
      if (
        event.conversationId &&
        activeConversationId &&
        event.conversationId !== activeConversationId
      ) {
        return;
      }
      scheduleRefresh();
    });

    return () => {
      offReply();
      offVoice();
      if (debounceRef.current !== null) {
        clearTimeout(debounceRef.current);
        debounceRef.current = null;
      }
    };
  }, [activeConversationId, loadUsage, loadMessages]);

  // Only user-initiated scope changes move focus; resolving a persisted profile
  // selection after async load must not steal focus on panel open.
  const handleScopeChange = (value: string) => {
    setAutoFocusProfileBack(value !== STATS_OVERALL_SELECTION);
    setSelection(value);
  };
  const handleSelectProfile = (key: string) => {
    setAutoFocusProfileBack(true);
    setSelection(key);
  };
  const handleProfileBack = () => {
    setAutoFocusProfileBack(false);
    setSelection(STATS_OVERALL_SELECTION);
  };

  const selectedProfile =
    selection === STATS_OVERALL_SELECTION
      ? null
      : (usage?.profiles.find((profile) => profileKey(profile) === selection) ?? null);
  const effectiveSelection = selectedProfile ? selection : STATS_OVERALL_SELECTION;

  // Returning from a profile scope restores focus to the scope selector.
  const previousEffectiveRef = useRef(effectiveSelection);
  useEffect(() => {
    const previous = previousEffectiveRef.current;
    previousEffectiveRef.current = effectiveSelection;
    if (
      previous !== STATS_OVERALL_SELECTION &&
      effectiveSelection === STATS_OVERALL_SELECTION
    ) {
      scopeTriggerRef.current?.focus();
    }
  }, [effectiveSelection]);

  let body: ReactNode;
  if (summaryDiagnostic !== null) {
    body = (
      <ErrorNotice
        operation="statistics.summary"
        diagnostic={summaryDiagnostic}
        onRetry={retrySummary}
        retrying={summaryRetrying}
      />
    );
  } else if (loading && !usage) {
    body = (
      <p className="flex items-center gap-2 text-sm text-muted-foreground" role="status">
        <Loader2 className="size-4 animate-spin" aria-hidden />
        Loading statistics…
      </p>
    );
  } else if (!activeConversationId) {
    body = <p className="text-sm text-muted-foreground">No conversation selected.</p>;
  } else if (!usage || !hasDialogueUsage(usage)) {
    body = (
      <p className="text-sm text-muted-foreground">No usage recorded for this dialogue yet.</p>
    );
  } else if (selectedProfile) {
    body = (
      <ProfileView
        profile={selectedProfile}
        onBack={handleProfileBack}
        autoFocusBack={autoFocusProfileBack}
        messages={messages}
        messagesLoading={messagesLoading}
        messagesError={messagesError}
        onMessagesRetry={() => loadMessages(activeConversationId)}
      />
    );
  } else {
    body = (
      <OverallView
        usage={usage}
        context={context}
        selectedProfileKey={effectiveSelection}
        onSelectProfile={handleSelectProfile}
        messages={messages}
        messagesLoading={messagesLoading}
        messagesError={messagesError}
        onMessagesRetry={() => loadMessages(activeConversationId)}
      />
    );
  }

  return (
    <aside
      id="stats-panel"
      aria-label="Dialogue statistics"
      style={{ width: layout.width, ...(layout.mode === "overlay" ? { top: overlayTop } : {}) }}
      className={cn(
        "flex min-h-0 min-w-0 flex-col border-l",
        layout.mode === "overlay"
          ? "absolute right-0 bottom-0 z-30 bg-card shadow-xl"
          : "relative h-full shrink-0 bg-card/40",
      )}
    >
      <StatsResizeHandle
        width={layout.width}
        min={layout.minWidth}
        max={layout.maxWidth}
        defaultWidth={STATS_PANEL_DEFAULT_WIDTH}
        onResize={setStatsPanelWidth}
      />
      <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-x-hidden overflow-y-auto">
        <header className="sticky top-0 z-10 flex min-w-0 flex-col gap-2.5 border-b bg-card/95 px-3.5 py-3 backdrop-blur">
          <div className="flex min-w-0 items-center justify-between gap-2">
            <h2 className="flex min-w-0 items-center gap-1.5 text-sm font-semibold">
              <ChartColumn className="size-4 shrink-0 text-muted-foreground" aria-hidden />
              <span className="truncate">Dialogue statistics</span>
            </h2>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              onClick={closeStatsPanel}
              aria-label="Close statistics"
              title="Close statistics"
            >
              <X className="size-4" aria-hidden />
            </Button>
          </div>
          <Select value={effectiveSelection} onValueChange={handleScopeChange}>
            <SelectTrigger
              ref={scopeTriggerRef}
              className="w-full"
              size="sm"
              aria-label="Statistics scope"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={STATS_OVERALL_SELECTION}>Overall</SelectItem>
              {usage?.profiles.map((profile) => {
                const key = profileKey(profile);
                return (
                  <SelectItem key={key} value={key}>
                    {formatModelRef(profile.kind, profile.profileId, profile.model)}
                  </SelectItem>
                );
              })}
            </SelectContent>
          </Select>
        </header>

        <div className="flex min-w-0 flex-col gap-3 px-3.5 py-3.5 motion-safe:animate-panel-in">{body}</div>
      </div>
    </aside>
  );
}
