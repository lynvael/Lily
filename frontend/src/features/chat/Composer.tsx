import { useEffect, useRef, type KeyboardEvent } from "react";
import { SendHorizontal, X } from "lucide-react";
import { Button } from "../../components/ui/button";
import { Textarea } from "../../components/ui/textarea";
import { MicButton } from "../voice";
import { useChatStore, selectActiveConversationLocked } from "../../stores/chatStore";
import { ContextIndicator } from "./ContextIndicator";

const MAX_TEXTAREA_HEIGHT = 160;

export function Composer() {
  const sending = useChatStore((state) => state.sending);
  const streaming = useChatStore((state) => state.streamingMessageId !== null);
  const activeConversationId = useChatStore((state) => state.activeConversationId);
  const hasConversation = activeConversationId !== null;
  const messagesLoaded = useChatStore((state) => state.messagesLoaded);
  const loadingMessages = useChatStore((state) => state.loadingMessages);
  const historyFetching = useChatStore((state) => state.historyFetching);
  const historyError = useChatStore((state) => state.historyError);
  const activeLocked = useChatStore(selectActiveConversationLocked);
  const value = useChatStore((state) =>
    state.activeConversationId === null
      ? ""
      : (state.drafts[state.activeConversationId] ?? ""),
  );
  const retainedFailure = useChatStore((state) =>
    state.activeConversationId === null
      ? undefined
      : state.failedSends[state.activeConversationId],
  );
  const setDraft = useChatStore((state) => state.setDraft);
  const restoreDraft = useChatStore((state) => state.restoreDraft);
  const clearFailedSend = useChatStore((state) => state.clearFailedSend);
  const sendMessage = useChatStore((state) => state.sendMessage);
  const textareaRef = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    const textarea = textareaRef.current;
    if (!textarea) {
      return;
    }
    textarea.style.height = "auto";
    textarea.style.height = `${Math.min(textarea.scrollHeight, MAX_TEXTAREA_HEIGHT)}px`;
  }, [value]);

  const activeFailure =
    activeLocked || !retainedFailure
      ? null
      : {
          message: retainedFailure.error,
          dismiss: () => clearFailedSend(retainedFailure.conversationId),
        };

  const historyReady = hasConversation && messagesLoaded;
  const submit = (): void => {
    const text = value.trim();
    if (
      !text ||
      sending ||
      streaming ||
      !historyReady ||
      activeLocked ||
      activeConversationId === null
    ) {
      return;
    }
    const conversationId = activeConversationId;
    setDraft(conversationId, "");
    void sendMessage(text).then((accepted) => {
      if (!accepted) {
        restoreDraft(conversationId, text);
      }
    });
  };

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>): void => {
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      submit();
    }
  };

  const disabled = !historyReady || sending || streaming || activeLocked;
  const placeholder = !hasConversation
    ? "Select or create a conversation first"
    : activeLocked
      ? "This conversation is being deleted"
      : !messagesLoaded
        ? loadingMessages || historyFetching || !historyError
          ? "Loading conversation…"
          : "Conversation history failed to load — retry to send"
        : streaming
          ? "Lily is typing — wait for the reply or stop generation"
          : "Write a message… (Enter to send, Shift+Enter for a new line)";

  return (
    <div className="border-t px-6 py-4">
      {activeFailure && (
        <div
          role="alert"
          className="mb-3 flex items-start justify-between gap-3 rounded-md border border-destructive/40 bg-destructive/10 px-4 py-2.5 text-sm text-foreground"
        >
          <span className="min-w-0 break-words">
            Message not sent: {activeFailure.message}
          </span>
          <button
            type="button"
            aria-label="Dismiss send error"
            onClick={activeFailure.dismiss}
            className="shrink-0 rounded p-0.5 text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <X className="size-4" aria-hidden />
          </button>
        </div>
      )}
      <div className="flex items-end gap-2">
        <MicButton />
        <Textarea
          id="chat-composer"
          ref={textareaRef}
          value={value}
          onChange={(event) => {
            if (activeConversationId !== null) {
              setDraft(activeConversationId, event.target.value);
            }
          }}
          onKeyDown={onKeyDown}
          placeholder={placeholder}
          aria-label="Message"
          disabled={disabled}
          rows={1}
          className="max-h-40 min-h-10 flex-1 resize-none"
        />
        <ContextIndicator />
        <Button
          type="button"
          onClick={submit}
          disabled={disabled || value.trim().length === 0}
          aria-label="Send message"
          className="size-10 shrink-0 p-0 transition-transform active:scale-95 motion-reduce:transition-none motion-reduce:active:scale-100"
        >
          <SendHorizontal className="size-4" aria-hidden />
        </Button>
      </div>
    </div>
  );
}
