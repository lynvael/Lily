import { MessageSquareText, Settings } from "lucide-react";
import { ConversationList } from "../features/chat";
import { useUiStore, type Screen } from "../stores/uiStore";
import { ThemeToggle } from "../components/common/ThemeToggle";
import { cn } from "cn";

const NAV_ITEMS: { screen: Screen; label: string; icon: typeof MessageSquareText }[] = [
  { screen: "chat", label: "Чат", icon: MessageSquareText },
  { screen: "settings", label: "Настройки", icon: Settings },
];

export function AppSidebar() {
  const screen = useUiStore((state) => state.screen);
  const setScreen = useUiStore((state) => state.setScreen);

  return (
    <aside className="flex h-full w-72 shrink-0 flex-col border-r bg-card/40">
      <div className="flex items-center justify-between gap-2 px-4 pt-4 pb-2">
        <div className="flex items-center gap-2">
          <img src="/lily.svg" alt="" className="size-7" />
          <span className="text-lg font-semibold tracking-tight">Lily</span>
        </div>
        <ThemeToggle />
      </div>

      <nav aria-label="Основная навигация" className="flex flex-col gap-1 px-3 py-2">
        {NAV_ITEMS.map(({ screen: target, label, icon: Icon }) => (
          <button
            key={target}
            type="button"
            aria-current={screen === target ? "page" : undefined}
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
          </button>
        ))}
      </nav>

      {screen === "chat" && <ConversationList />}
    </aside>
  );
}
