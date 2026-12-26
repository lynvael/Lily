import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { SendHorizontal } from "lucide-react";
import { Button } from "../../components/ui/button";
import { Textarea } from "../../components/ui/textarea";
import { MicButton } from "../voice";
import { useChatStore } from "../../stores/chatStore";
import { ContextIndicator } from "./ContextIndicator";

const MAX_TEXTAREA_HEIGHT = 160;

export function Composer() {
  const [value, setValue] = useState("");
  const sending = useChatStore((state) => state.sending);
  const streaming = useChatStore((state) => state.streamingMessageId !== null);
  const hasConversation = useChatStore((state) => state.activeConversationId !== null);
  const messagesLoaded = useChatStore((state) => state.messagesLoaded);
  const loadingMessages = useChatStore((state) => state.loadingMessages);
  const historyError = useChatStore((state) => state.historyError);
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

  const historyReady = hasConversation && messagesLoaded;
  const submit = (): void => {
    const text = value.trim();
    if (!text || sending || streaming || !historyReady) {
      return;
    }
    setValue("");
    void sendMessage(text);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>): void => {
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      submit();
    }
  };

  const disabled = !historyReady || sending || streaming;
  const placeholder = !hasConversation
    ? "Select or create a conversation first"
    : !messagesLoaded
      ? loadingMessages || !historyError
        ? "Loading conversation…"
        : "Conversation history failed to load — retry to send"
      : streaming
        ? "Lily is typing — wait for the reply or stop generation"
        : "Write a message… (Enter to send, Shift+Enter for a new line)";

  return (
    <div className="border-t px-6 py-4">
      <div className="flex items-end gap-2">
        <MicButton />
        <Textarea
          id="chat-composer"
          ref={textareaRef}
          value={value}
          onChange={(event) => setValue(event.target.value)}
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
