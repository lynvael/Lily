import { useEffect, useId, useRef, useState } from "react";
import { Loader2, Pencil, Plus, Trash2 } from "lucide-react";
import { cn } from "cn";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "../../components/ui/alert-dialog";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { GeneratingMarker } from "../../components/common/GeneratingMarker";
import type { ConversationSummary } from "../../lib/backend";
import { validateConversationTitle } from "../../lib/conversationTitle";
import { showGeneratingMarker } from "../../stores/backgroundGeneration";
import { useChatStore } from "../../stores/chatStore";

interface SeenConversations {
  sawLoading: boolean;
  settled: boolean;
  ids: Set<string>;
  entering: Set<string>;
}

const ROW_ACTION_CLASS = cn(
  "rounded p-1.5 text-muted-foreground transition-opacity",
  "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100",
  "focus-visible:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
  "disabled:pointer-events-none",
);

function RenameConversationForm({
  conversation,
  onClose,
}: {
  conversation: ConversationSummary;
  onClose: (restoreFocus: boolean) => void;
}) {
  const renameConversation = useChatStore((state) => state.renameConversation);
  const [value, setValue] = useState(conversation.title);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const formRef = useRef<HTMLFormElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const mountedRef = useRef(true);
  const errorId = useId();

  useEffect(() => {
    inputRef.current?.focus();
    inputRef.current?.select();
  }, []);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const focusIsLocal = (): boolean => {
    const active = document.activeElement;
    if (active === null || active === document.body) {
      return true;
    }
    return formRef.current !== null && formRef.current.contains(active);
  };

  const submit = async (): Promise<void> => {
    if (saving) {
      return;
    }
    const validation = validateConversationTitle(value);
    if (!validation.ok) {
      setError(validation.message);
      inputRef.current?.focus();
      return;
    }
    if (validation.title === conversation.title) {
      onClose(true);
      return;
    }
    setError(null);
    setSaving(true);
    const ok = await renameConversation(conversation.id, validation.title);
    if (!mountedRef.current) {
      return;
    }
    const restoreFocus = focusIsLocal();
    setSaving(false);
    if (ok) {
      onClose(restoreFocus);
    } else if (restoreFocus) {
      inputRef.current?.focus();
    }
  };

  return (
    <form
      ref={formRef}
      className="flex flex-col gap-1 px-1 py-1"
      onSubmit={(event) => {
        event.preventDefault();
        void submit();
      }}
    >
      <Input
        ref={inputRef}
        value={value}
        onChange={(event) => {
          setValue(event.target.value);
          if (error !== null) {
            setError(null);
          }
        }}
        onKeyDown={(event) => {
          if (event.key === "Escape") {
            event.preventDefault();
            if (!saving) {
              onClose(true);
            }
          }
        }}
        onBlur={() => {
          if (!saving) {
            onClose(false);
          }
        }}
        aria-label="Conversation title"
        aria-invalid={error !== null || undefined}
        aria-describedby={error !== null ? errorId : undefined}
        aria-busy={saving || undefined}
        readOnly={saving}
        className="h-8 text-sm"
      />
      {error !== null && (
        <p id={errorId} role="alert" className="px-1 text-xs text-destructive">
          {error}
        </p>
      )}
    </form>
  );
}

export function ConversationList() {
  const conversations = useChatStore((state) => state.conversations);
  const deletingConversationIds = useChatStore((state) => state.deletingConversationIds);
  const activeConversationId = useChatStore((state) => state.activeConversationId);
  const pendingConversationId = useChatStore((state) => state.pendingConversationId);
  const generatingConversationIds = useChatStore((state) => state.generatingConversationIds);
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
  const [editingConversationId, setEditingConversationId] = useState<string | null>(null);
  const [deleteTargetId, setDeleteTargetId] = useState<string | null>(null);
  const [deleteFocusRequest, setDeleteFocusRequest] = useState<{
    id: string;
    index: number;
  } | null>(null);
  const markerIdPrefix = useId();
  const mountedRef = useRef(true);
  const focusRowAfterEditRef = useRef<string | null>(null);
  const rowButtonRefs = useRef(new Map<string, HTMLButtonElement>());
  const newButtonRef = useRef<HTMLButtonElement>(null);
  const deleteTriggerRef = useRef<HTMLButtonElement | null>(null);
  const restoreDeleteFocusRef = useRef(false);
  const confirmedDeleteRef = useRef(false);

  const deleteTarget =
    deleteTargetId === null
      ? null
      : (conversations.find((conversation) => conversation.id === deleteTargetId) ?? null);

  useEffect(() => {
    if (editingConversationId !== null) {
      return;
    }
    const id = focusRowAfterEditRef.current;
    focusRowAfterEditRef.current = null;
    if (id !== null) {
      rowButtonRefs.current.get(id)?.focus();
    }
  }, [editingConversationId]);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    if (deleteTargetId !== null || !restoreDeleteFocusRef.current) {
      return;
    }
    restoreDeleteFocusRef.current = false;
    deleteTriggerRef.current?.focus();
  }, [deleteTargetId]);

  useEffect(() => {
    if (deleteFocusRequest === null) {
      return;
    }
    const active = document.activeElement;
    const trigger = deleteTriggerRef.current;
    const focusMovedElsewhere =
      active !== null &&
      active !== document.body &&
      active !== trigger &&
      !(trigger?.contains(active) ?? false);
    if (focusMovedElsewhere) {
      return;
    }
    const { id, index } = deleteFocusRequest;
    const state = useChatStore.getState();
    if (state.deletedConversationIds.includes(id)) {
      const remaining = state.conversations;
      const target = remaining[Math.min(index, remaining.length - 1)];
      const targetButton = target ? rowButtonRefs.current.get(target.id) : null;
      (targetButton ?? newButtonRef.current)?.focus();
    } else {
      deleteTriggerRef.current?.focus();
    }
  }, [deleteFocusRequest]);

  const closeEditing = (restoreFocus: boolean): void => {
    if (editingConversationId === null) {
      return;
    }
    if (restoreFocus) {
      focusRowAfterEditRef.current = editingConversationId;
    }
    setEditingConversationId(null);
  };

  const confirmDelete = (): void => {
    if (deleteTarget === null) {
      return;
    }
    const id = deleteTarget.id;
    const index = conversations.findIndex((conversation) => conversation.id === id);
    confirmedDeleteRef.current = true;
    setDeleteTargetId(null);
    void deleteConversation(id).then(() => {
      if (!mountedRef.current) {
        return;
      }
      const active = document.activeElement;
      const trigger = deleteTriggerRef.current;
      const focusMovedElsewhere =
        active !== null &&
        active !== document.body &&
        active !== trigger &&
        !(trigger?.contains(active) ?? false);
      if (focusMovedElsewhere) {
        return;
      }
      setDeleteFocusRequest({ id, index });
    });
  };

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
          ref={newButtonRef}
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
            const isEditing = conversation.id === editingConversationId;
            const isBusy = isPending || isDeleting;
            const showMarker =
              !isBusy &&
              showGeneratingMarker(
                generatingConversationIds,
                conversation.id,
                activeConversationId,
              );
            const markerId = showMarker
              ? `${markerIdPrefix}-generating-${conversation.id}`
              : undefined;
            return (
              <li
                key={conversation.id}
                className={cn(
                  "group relative",
                  entering.has(conversation.id) && "motion-safe:animate-fade-in",
                )}
              >
                {isEditing ? (
                  <RenameConversationForm
                    conversation={conversation}
                    onClose={closeEditing}
                  />
                ) : (
                  <>
                    <button
                      type="button"
                      ref={(node) => {
                        if (node !== null) {
                          rowButtonRefs.current.set(conversation.id, node);
                        } else {
                          rowButtonRefs.current.delete(conversation.id);
                        }
                      }}
                      aria-current={isActive ? "true" : undefined}
                      aria-busy={isBusy || undefined}
                      aria-describedby={markerId}
                      disabled={isDeleting}
                      onClick={() => void selectConversation(conversation.id)}
                      className={cn(
                        "w-full rounded-md px-3 py-2 pr-20 text-left text-sm transition-colors",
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
                    <div className="absolute top-1/2 right-1.5 flex -translate-y-1/2 items-center gap-0.5">
                      {showMarker && <GeneratingMarker descriptionId={markerId} />}
                      <button
                        type="button"
                        aria-label={`Rename conversation "${conversation.title}"`}
                        title="Rename conversation"
                        disabled={isDeleting}
                        onClick={() => setEditingConversationId(conversation.id)}
                        className={cn(
                          ROW_ACTION_CLASS,
                          "hover:bg-accent/60 hover:text-foreground",
                          isDeleting && "opacity-50",
                        )}
                      >
                        <Pencil className="size-3.5" aria-hidden />
                      </button>
                      <button
                        type="button"
                        aria-label={`Delete conversation "${conversation.title}"`}
                        title={isDeleting ? "Deleting conversation" : "Delete conversation"}
                        aria-haspopup="dialog"
                        disabled={isDeleting}
                        aria-busy={isDeleting || undefined}
                        onClick={(event) => {
                          deleteTriggerRef.current = event.currentTarget;
                          confirmedDeleteRef.current = false;
                          setDeleteTargetId(conversation.id);
                        }}
                        className={cn(
                          ROW_ACTION_CLASS,
                          isDeleting && "opacity-100",
                          "hover:bg-destructive/15 hover:text-destructive",
                        )}
                      >
                        {isDeleting ? (
                          <Loader2 className="size-3.5 animate-spin" aria-hidden />
                        ) : (
                          <Trash2 className="size-3.5" aria-hidden />
                        )}
                      </button>
                    </div>
                  </>
                )}
              </li>
            );
          })}
        </ul>
      </div>

      {deleteTarget !== null && (
        <AlertDialog
          open
          onOpenChange={(open) => {
            if (!open) {
              restoreDeleteFocusRef.current = !confirmedDeleteRef.current;
              setDeleteTargetId(null);
            }
          }}
        >
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>Delete conversation?</AlertDialogTitle>
              <AlertDialogDescription>
                {`Delete "${deleteTarget.title}"? This cannot be undone.`}
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel autoFocus>Cancel</AlertDialogCancel>
              <AlertDialogAction variant="destructive" onClick={confirmDelete}>
                Delete
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      )}
    </div>
  );
}
