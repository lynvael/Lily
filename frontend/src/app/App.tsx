import { useEffect } from "react";
import { AppSidebar } from "./AppSidebar";
import { ChatScreen } from "../pages/chat";
import { useReplyEvents } from "./useReplyEvents";
import { openJournalWindow } from "./openJournalWindow";
import { SettingsScreen } from "../pages/settings";
import { VoicePanel } from "../widgets/voice-panel";
import { useVoiceDraftRecovery } from "./useVoiceDraftRecovery";
import { useVoiceEvents } from "./useVoiceEvents";
import { useChatStore } from "../entities/conversation";
import { useProfilesStore } from "../entities/profile";
import { useSettingsStore } from "../entities/settings";
import { useAppStore } from "./appStore";
import { useVoiceStore } from "../entities/voice";

export default function App() {
  const screen = useAppStore((state) => state.screen);
  const theme = useAppStore((state) => state.theme);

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
  useVoiceDraftRecovery();

  useEffect(() => {
    void Promise.all([
      useChatStore.getState().loadHistory(),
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
