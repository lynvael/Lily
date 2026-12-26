import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { ChartColumn, Loader2, X } from "lucide-react";
import { cn } from "cn";
import { Button } from "../../components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "../../components/ui/select";
import { getBackend, type DialogueMessages, type DialogueUsage } from "../../lib/backend";
import { errorMessage } from "../../lib/utils";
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

const REFRESH_DEBOUNCE_MS = 500;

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

  const [usage, setUsage] = useState<DialogueUsage | null>(null);
  const [loading, setLoading] = useState(activeConversationId !== null);
  const [error, setError] = useState<string | null>(null);
  const [messages, setMessages] = useState<DialogueMessages | null>(null);
  const [messagesLoading, setMessagesLoading] = useState(activeConversationId !== null);
  const [messagesError, setMessagesError] = useState<string | null>(null);
  const requestSeqRef = useRef(0);
  const messagesRequestSeqRef = useRef(0);
  const debounceRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const scopeTriggerRef = useRef<HTMLButtonElement>(null);
  const [autoFocusProfileBack, setAutoFocusProfileBack] = useState(false);

  const loadUsage = useCallback(async (conversationId: string | null) => {
    const seq = ++requestSeqRef.current;
    if (!conversationId) {
      setUsage(null);
      setError(null);
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const result = await getBackend().getDialogueUsage(conversationId);
      if (requestSeqRef.current !== seq) {
        return;
      }
      setUsage(result);
      setLoading(false);
    } catch (caught) {
      if (requestSeqRef.current !== seq) {
        return;
      }
      setError(errorMessage(caught));
      setLoading(false);
    }
  }, []);

  const loadMessages = useCallback(async (conversationId: string | null) => {
    const seq = ++messagesRequestSeqRef.current;
    if (!conversationId) {
      setMessages(null);
      setMessagesError(null);
      setMessagesLoading(false);
      return;
    }
    setMessagesLoading(true);
    setMessagesError(null);
    try {
      const result = await getBackend().getDialogueMessages(conversationId);
      if (messagesRequestSeqRef.current !== seq) {
        return;
      }
      setMessages(result);
      setMessagesLoading(false);
    } catch (caught) {
      if (messagesRequestSeqRef.current !== seq) {
        return;
      }
      setMessagesError(errorMessage(caught));
      setMessagesLoading(false);
    }
  }, []);

  // Load on open and whenever the active conversation changes (the panel is
  // remounted per conversation by ChatScreen, so local state starts empty).
  useEffect(() => {
    const timer = setTimeout(() => {
      void loadUsage(activeConversationId);
      void loadMessages(activeConversationId);
    }, 0);
    return () => {
      clearTimeout(timer);
      requestSeqRef.current += 1;
      messagesRequestSeqRef.current += 1;
    };
  }, [activeConversationId, loadUsage, loadMessages]);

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
  if (loading && !usage) {
    body = (
      <p className="flex items-center gap-2 text-sm text-muted-foreground" role="status">
        <Loader2 className="size-4 animate-spin" aria-hidden />
        Loading statistics…
      </p>
    );
  } else if (!activeConversationId) {
    body = <p className="text-sm text-muted-foreground">No conversation selected.</p>;
  } else if (error) {
    body = (
      <div className="flex flex-col items-start gap-2">
        <p role="alert" className="text-xs break-words text-destructive">
          {error}
        </p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => void loadUsage(activeConversationId)}
        >
          Retry
        </Button>
      </div>
    );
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
        onMessagesRetry={() => void loadMessages(activeConversationId)}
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
        onMessagesRetry={() => void loadMessages(activeConversationId)}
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
