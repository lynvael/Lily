import { Plus, Trash2 } from "lucide-react";
import { Button } from "../../components/ui/button";
import { useChatStore } from "../../stores/chatStore";
import { cn } from "cn";

export function ConversationList() {
  const conversations = useChatStore((state) => state.conversations);
  const activeConversationId = useChatStore((state) => state.activeConversationId);
  const loadingList = useChatStore((state) => state.loadingList);
  const selectConversation = useChatStore((state) => state.selectConversation);
  const createConversation = useChatStore((state) => state.createConversation);
  const deleteConversation = useChatStore((state) => state.deleteConversation);

  return (
    <div className="flex min-h-0 flex-1 flex-col border-t">
      <div className="flex items-center justify-between px-4 pt-3 pb-1">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
          Conversations
        </h2>
        <Button
          variant="ghost"
          size="sm"
          onClick={() => void createConversation()}
          aria-label="Create conversation"
          title="Create conversation"
          className="h-7 px-2 text-muted-foreground"
        >
          <Plus className="size-4" aria-hidden />
          New
        </Button>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-3">
        {loadingList && conversations.length === 0 && (
          <p className="px-2 py-3 text-sm text-muted-foreground">Loading…</p>
        )}

        {!loadingList && conversations.length === 0 && (
          <p className="px-2 py-3 text-sm text-muted-foreground">
            No conversations yet — create the first one.
          </p>
        )}

        <ul className="flex flex-col gap-0.5">
          {conversations.map((conversation) => {
            const isActive = conversation.id === activeConversationId;
            return (
              <li key={conversation.id} className="group relative">
                <button
                  type="button"
                  aria-current={isActive ? "true" : undefined}
                  onClick={() => void selectConversation(conversation.id)}
                  className={cn(
                    "w-full truncate rounded-md px-3 py-2 pr-9 text-left text-sm transition-colors",
                    "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                    isActive
                      ? "bg-accent text-accent-foreground"
                      : "text-muted-foreground hover:bg-accent/60 hover:text-foreground",
                  )}
                >
                  {conversation.title}
                </button>
                <button
                  type="button"
                  aria-label={`Delete conversation "${conversation.title}"`}
                  title="Delete conversation"
                  onClick={() => void deleteConversation(conversation.id)}
                  className={cn(
                    "absolute top-1/2 right-1.5 -translate-y-1/2 rounded p-1.5 text-muted-foreground",
                    "opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100",
                    "hover:bg-destructive/15 hover:text-destructive",
                    "focus-visible:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                  )}
                >
                  <Trash2 className="size-3.5" aria-hidden />
                </button>
              </li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}
