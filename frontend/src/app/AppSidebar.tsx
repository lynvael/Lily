import { useId, useState } from "react";
import { AppWindow, MessageSquareText, ScrollText, Settings } from "lucide-react";
import { ConversationList } from "../features/chat";
import { openJournalWindow } from "../features/journal/openJournalWindow";
import { useUiStore, type Screen } from "../stores/uiStore";
import { useChatStore } from "../stores/chatStore";
import { ThemeToggle } from "../components/common/ThemeToggle";
import { GeneratingMarker } from "../components/common/GeneratingMarker";
import { errorMessage } from "../lib/utils";
import { cn } from "cn";

const NAV_ITEMS: { screen: Screen; label: string; icon: typeof MessageSquareText }[] = [
  { screen: "chat", label: "Chat", icon: MessageSquareText },
  { screen: "settings", label: "Settings", icon: Settings },
];

export function AppSidebar() {
  const screen = useUiStore((state) => state.screen);
  const setScreen = useUiStore((state) => state.setScreen);
  const anyGenerating = useChatStore((state) => state.generatingConversationIds.length > 0);
  const generationAnnouncement = useChatStore((state) => state.generationAnnouncement);
  const chatMarkerId = `${useId()}-generating`;
  const [journalError, setJournalError] = useState<string | null>(null);

  const handleOpenJournal = (): void => {
    setJournalError(null);
    void openJournalWindow().catch((error: unknown) => {
      setJournalError(errorMessage(error));
    });
  };

  return (
    <aside className="flex h-full w-72 shrink-0 flex-col border-r bg-card/40">
      <div className="flex items-center justify-between gap-2 px-4 pt-4 pb-2">
        <div className="flex items-center gap-2">
          <img src="/lily.svg" alt="" className="size-7" />
          <span className="text-lg font-semibold tracking-tight">Lily</span>
        </div>
        <ThemeToggle />
      </div>

      <nav aria-label="Main navigation" className="flex flex-col gap-1 px-3 py-2">
        {NAV_ITEMS.map(({ screen: target, label, icon: Icon }) => {
          const showChatMarker =
            target === "chat" && screen === "settings" && anyGenerating;
          return (
            <button
              key={target}
              type="button"
              aria-current={screen === target ? "page" : undefined}
              aria-describedby={showChatMarker ? chatMarkerId : undefined}
              onClick={() => setScreen(target)}
              className={cn(
                "flex items-center gap-2 rounded-md px-3 py-2 text-sm font-medium transition-colors",
                "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                screen === target
                  ? "bg-accent text-accent-foreground"
                  : "text-muted-foreground hover:bg-accent/60 hover:text-foreground",
              )}
            >
              <Icon className="size-4" aria-hidden />
              {label}
              {showChatMarker && (
                <GeneratingMarker
                  className="ml-auto"
                  descriptionId={chatMarkerId}
                />
              )}
            </button>
          );
        })}
      </nav>
      <span role="status" aria-live="polite" className="sr-only">
        {generationAnnouncement !== null && (
          <span key={generationAnnouncement.seq}>{generationAnnouncement.text}</span>
        )}
      </span>

      <div className="px-3 pb-2">
        <div className="mx-3 mb-2 h-px bg-border" aria-hidden />
        <button
          type="button"
          aria-label="Open journal window"
          title="Journal — open log viewer (Ctrl+Shift+L)"
          onClick={handleOpenJournal}
          className={cn(
            "flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm font-medium transition-colors",
            "text-muted-foreground hover:bg-accent/60 hover:text-foreground",
            "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
          )}
        >
          <ScrollText className="size-4" aria-hidden />
          Journal
          <AppWindow className="ml-auto size-3.5 text-muted-foreground" aria-hidden />
        </button>
        {journalError !== null ? (
          <p role="alert" className="mt-1 px-3 text-xs break-words text-destructive">
            Could not open the journal window: {journalError}
          </p>
        ) : null}
      </div>

      {screen === "chat" && <ConversationList />}
    </aside>
  );
}
