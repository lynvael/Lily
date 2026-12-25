import { useEffect, useRef, useState } from "react";
import { AppSidebar } from "./AppSidebar";
import { ChatScreen, useReplyEvents } from "../features/chat";
import { openJournalWindow } from "../features/journal/openJournalWindow";
import { SettingsScreen } from "../features/settings";
import { useVoiceEvents } from "../features/voice";
import { useChatStore } from "../stores/chatStore";
import { useProfilesStore } from "../stores/profilesStore";
import { useUiStore } from "../stores/uiStore";
import { useVoiceStore } from "../stores/voiceStore";

export default function App() {
  const screen = useUiStore((state) => state.screen);
  const theme = useUiStore((state) => state.theme);
  const activeConversationId = useChatStore((state) => state.activeConversationId);
  const micEnabled = useVoiceStore((state) => state.micEnabled);
  const voiceConversationId = useVoiceStore((state) => state.conversationId);
  const [initialized, setInitialized] = useState(false);
  const previousActiveRef = useRef<string | null | undefined>(undefined);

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
    let cancelled = false;
    void Promise.all([
      useChatStore.getState().loadConversations(),
      useVoiceStore.getState().loadStatus(),
      useProfilesStore.getState().load(),
    ]).finally(() => {
      if (!cancelled) {
        setInitialized(true);
      }
    });
    return () => {
      cancelled = true;
    };
  }, []);

  // Voice session target follows the active conversation while the mic is on:
  // EnableMic(newId) switches the session target (ports.md). Only real
  // conversation switches after the initial load may touch the mic — the first
  // sync just records the loaded conversation so micEnabled=true from
  // GetVoiceStatus/loadConversations is not toggled on startup.
  useEffect(() => {
    if (!initialized) {
      return;
    }
    const previousActive = previousActiveRef.current;
    previousActiveRef.current = activeConversationId;
    if (previousActive === undefined || previousActive === activeConversationId) {
      return;
    }
    if (!micEnabled) {
      return;
    }
    if (!activeConversationId) {
      void useVoiceStore.getState().disableMic();
      return;
    }
    if (voiceConversationId !== activeConversationId) {
      void useVoiceStore.getState().enableMic(activeConversationId);
    }
  }, [initialized, activeConversationId, micEnabled, voiceConversationId]);

  return (
    <div className="flex h-dvh overflow-hidden bg-background text-foreground">
      <AppSidebar />
      <main className="min-w-0 flex-1">
        {screen === "chat" ? <ChatScreen /> : <SettingsScreen />}
      </main>
    </div>
  );
}
