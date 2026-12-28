import { useEffect } from "react";
import { AppSidebar } from "./AppSidebar";
import { ChatScreen, useReplyEvents } from "../features/chat";
import { openJournalWindow } from "../features/journal/openJournalWindow";
import { SettingsScreen } from "../features/settings";
import { VoicePanel, useVoiceEvents } from "../features/voice";
import { useChatStore } from "../stores/chatStore";
import { useProfilesStore } from "../stores/profilesStore";
import { useSettingsStore } from "../stores/settingsStore";
import { useUiStore } from "../stores/uiStore";
import { useVoiceStore } from "../stores/voiceStore";

export default function App() {
  const screen = useUiStore((state) => state.screen);
  const theme = useUiStore((state) => state.theme);

  useEffect(() => {
    document.documentElement.classList.toggle("dark", theme === "dark");
  }, [theme]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.isComposing || event.repeat) {
        return;
      }
      if (!event.ctrlKey || !event.shiftKey || event.altKey || event.metaKey) {
        return;
      }
      if (event.code !== "KeyL") {
        return;
      }
      event.preventDefault();
      void openJournalWindow().catch(() => undefined);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  // Stream and voice subscriptions live at App level: generation must not
  // be lost when switching to the settings screen.
  useReplyEvents();
  useVoiceEvents();

  useEffect(() => {
    void Promise.all([
      useChatStore.getState().loadConversations(),
      useSettingsStore.getState().load(),
      useVoiceStore.getState().loadStatus(),
      useProfilesStore.getState().load(),
    ]).catch(() => undefined);
  }, []);

  const voiceControl = <VoicePanel screen={screen} />;

  return (
    <div className="flex h-dvh overflow-hidden bg-background text-foreground">
      <AppSidebar />
      <main className="min-w-0 flex-1">
        {screen === "chat" ? (
          <ChatScreen voiceControl={voiceControl} />
        ) : (
          <SettingsScreen bottomPanel={voiceControl} />
        )}
      </main>
    </div>
  );
}
