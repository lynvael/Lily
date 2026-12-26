import { useState } from "react";
import { Loader2, Plus, Trash2 } from "lucide-react";
import { Button } from "../../components/ui/button";
import { useChatStore } from "../../stores/chatStore";
import { cn } from "cn";

interface SeenConversations {
  sawLoading: boolean;
  settled: boolean;
  ids: Set<string>;
  entering: Set<string>;
}

export function ConversationList() {
  const conversations = useChatStore((state) => state.conversations);
  const deletingConversationIds = useChatStore((state) => state.deletingConversationIds);
  const activeConversationId = useChatStore((state) => state.activeConversationId);
  const pendingConversationId = useChatStore((state) => state.pendingConversationId);
  const loadingList = useChatStore((state) => state.loadingList);
  const selectConversation = useChatStore((state) => state.selectConversation);
  const createConversation = useChatStore((state) => state.createConversation);
  const deleteConversation = useChatStore((state) => state.deleteConversation);
  const [seen, setSeen] = useState<SeenConversations>(() => ({
    sawLoading: false,
    settled: false,
    ids: new Set(),
    entering: new Set(),
  }));

  // Rows added after the first settled list fade in; existing rows do not.
  let current = seen;
  if (loadingList) {
    if (!current.sawLoading) {
      current = { ...current, sawLoading: true };
      setSeen(current);
    }
  } else if (current.sawLoading) {
    if (!current.settled) {
      current = {
        sawLoading: true,
        settled: true,
        ids: new Set(conversations.map((conversation) => conversation.id)),
        entering: new Set(),
      };
      setSeen(current);
    } else {
      const fresh = conversations.filter((conversation) => !current.ids.has(conversation.id));
      if (fresh.length > 0) {
        const freshIds = fresh.map((conversation) => conversation.id);
        current = {
          sawLoading: true,
          settled: true,
          ids: new Set([...current.ids, ...freshIds]),
          entering: new Set([...current.entering, ...freshIds]),
        };
        setSeen(current);
      }
    }
  }
  const entering = current.entering;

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
            const isPending = conversation.id === pendingConversationId;
            const isDeleting = deletingConversationIds.includes(conversation.id);
            const isBusy = isPending || isDeleting;
            return (
              <li
                key={conversation.id}
                className={cn(
                  "group relative",
                  entering.has(conversation.id) && "motion-safe:animate-fade-in",
                )}
              >
                <button
                  type="button"
                  aria-current={isActive ? "true" : undefined}
                  aria-busy={isBusy || undefined}
                  disabled={isDeleting}
                  onClick={() => void selectConversation(conversation.id)}
                  className={cn(
                    "w-full rounded-md px-3 py-2 pr-9 text-left text-sm transition-colors",
                    "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                    "disabled:cursor-not-allowed disabled:opacity-70",
                    isActive
                      ? "bg-accent text-accent-foreground"
                      : "text-muted-foreground hover:bg-accent/60 hover:text-foreground",
                  )}
                >
                  <span className="flex min-w-0 items-center gap-2">
                    <span className="truncate">{conversation.title}</span>
                    {isBusy && (
                      <>
                        <Loader2
                          className="size-3.5 shrink-0 animate-spin text-muted-foreground"
                          aria-hidden
                        />
                        <span className="sr-only">
                          {isDeleting ? "Deleting…" : "Switching…"}
                        </span>
                      </>
                    )}
                  </span>
                </button>
                <button
                  type="button"
                  aria-label={`Delete conversation "${conversation.title}"`}
                  title={isDeleting ? "Deleting conversation" : "Delete conversation"}
                  disabled={isDeleting}
                  aria-busy={isDeleting || undefined}
                  onClick={() => void deleteConversation(conversation.id)}
                  className={cn(
                    "absolute top-1/2 right-1.5 -translate-y-1/2 rounded p-1.5 text-muted-foreground",
                    "transition-opacity",
                    isDeleting
                      ? "cursor-not-allowed opacity-100"
                      : "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100",
                    "hover:bg-destructive/15 hover:text-destructive",
                    "focus-visible:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                  )}
                >
                  {isDeleting ? (
                    <Loader2 className="size-3.5 animate-spin" aria-hidden />
                  ) : (
                    <Trash2 className="size-3.5" aria-hidden />
                  )}
                </button>
              </li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}
