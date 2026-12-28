import { useId, useLayoutEffect, useRef, type KeyboardEvent, type ReactNode } from "react";
import { SendHorizontal } from "lucide-react";
import { Button } from "../../components/ui/button";
import { Textarea } from "../../components/ui/textarea";
import { ErrorNotice } from "../../components/common/ErrorNotice";
import { useChatStore, selectActiveConversationLocked } from "../../stores/chatStore";
import { useSettingsStore } from "../../stores/settingsStore";
import { ContextIndicator } from "./ContextIndicator";
import { useLlmProfileSelector } from "./useLlmProfileSelector";

const MAX_TEXTAREA_HEIGHT = 160;

export function Composer({ voiceControl }: { voiceControl: ReactNode }) {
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
  const profileSwitching = useSettingsStore((state) => state.profileSwitch.pending);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const profileHintId = useId();
  const selector = useLlmProfileSelector();

  useLayoutEffect(() => {
    const textarea = textareaRef.current;
    if (!textarea) {
      return;
    }
    const resize = (): void => {
      if (value === "") {
        textarea.style.height = "";
        return;
      }
      textarea.style.height = "auto";
      textarea.style.height = `${Math.min(textarea.scrollHeight, MAX_TEXTAREA_HEIGHT)}px`;
    };
    resize();
    let lastWidth = textarea.clientWidth;
    const observer = new ResizeObserver(() => {
      if (textarea.clientWidth !== lastWidth) {
        lastWidth = textarea.clientWidth;
        resize();
      }
    });
    observer.observe(textarea);
    return () => observer.disconnect();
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
      activeConversationId === null ||
      profileSwitching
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
        <ErrorNotice
          operation="conversation.send"
          diagnostic={activeFailure.message}
          onDismiss={activeFailure.dismiss}
          className="mb-3"
        />
      )}
      <div className="rounded-2xl border border-input bg-background shadow-xs transition-[color,box-shadow] focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/50 dark:bg-input/30">
        <div className="flex items-end gap-1.5 p-1.5">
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
            aria-describedby={profileSwitching ? profileHintId : undefined}
            disabled={disabled}
            rows={1}
            className="field-sizing-fixed max-h-40 min-h-10 flex-1 resize-none overflow-y-auto border-0 bg-transparent px-2.5 py-2 shadow-none focus-visible:border-0 focus-visible:ring-0 dark:bg-transparent"
          />
          <Button
            type="button"
            onClick={submit}
            disabled={disabled || value.trim().length === 0 || profileSwitching}
            aria-label="Send message"
            aria-describedby={profileSwitching ? profileHintId : undefined}
            title={profileSwitching ? "Applying the selected LLM profile…" : undefined}
            className="size-10 shrink-0 rounded-xl p-0 transition-transform active:scale-95 motion-reduce:transition-none motion-reduce:active:scale-100"
          >
            <SendHorizontal className="size-4" aria-hidden />
          </Button>
        </div>
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-2">
        {voiceControl}
        <div className="order-2 ml-auto flex shrink-0 flex-wrap items-center justify-end gap-1.5">
          <ContextIndicator />
          {selector.control}
          {profileSwitching && (
            <span
              id={profileHintId}
              className="text-xs whitespace-nowrap text-muted-foreground"
            >
              Applying profile…
            </span>
          )}
        </div>
      </div>
      {selector.notice}
    </div>
  );
}
