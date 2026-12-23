import { useEffect } from "react";
import { AppSidebar } from "./AppSidebar";
import { ChatScreen, useReplyEvents } from "../features/chat";
import { SettingsScreen } from "../features/settings";
import { useChatStore } from "../stores/chatStore";
import { useUiStore } from "../stores/uiStore";

export default function App() {
  const screen = useUiStore((state) => state.screen);
  const theme = useUiStore((state) => state.theme);

  useEffect(() => {
    document.documentElement.classList.toggle("dark", theme === "dark");
  }, [theme]);

  // Подписка на события стрима живёт на уровне App: генерация не должна
  // теряться при переключении на экран настроек.
  useReplyEvents();

  useEffect(() => {
    void useChatStore.getState().loadConversations();
  }, []);

  return (
    <div className="flex h-dvh overflow-hidden bg-background text-foreground">
      <AppSidebar />
      <main className="min-w-0 flex-1">
        {screen === "chat" ? <ChatScreen /> : <SettingsScreen />}
      </main>
    </div>
  );
}
