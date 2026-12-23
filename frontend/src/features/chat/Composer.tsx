import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { SendHorizontal } from "lucide-react";
import { Button } from "../../components/ui/button";
import { Textarea } from "../../components/ui/textarea";
import { useChatStore } from "../../stores/chatStore";

const MAX_TEXTAREA_HEIGHT = 160;

export function Composer() {
  const [value, setValue] = useState("");
  const sending = useChatStore((state) => state.sending);
  const streaming = useChatStore((state) => state.streamingMessageId !== null);
  const hasConversation = useChatStore((state) => state.activeConversationId !== null);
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

  const submit = (): void => {
    const text = value.trim();
    if (!text || sending || streaming) {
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

  const disabled = !hasConversation || sending || streaming;
  const placeholder = !hasConversation
    ? "Сначала выберите или создайте диалог"
    : streaming
      ? "Lily печатает — дождитесь окончания или остановите генерацию"
      : "Напишите сообщение… (Enter — отправить, Shift+Enter — новая строка)";

  return (
    <div className="border-t px-6 py-4">
      <div className="flex items-end gap-2">
        <Textarea
          id="chat-composer"
          ref={textareaRef}
          value={value}
          onChange={(event) => setValue(event.target.value)}
          onKeyDown={onKeyDown}
          placeholder={placeholder}
          aria-label="Сообщение"
          disabled={disabled}
          rows={1}
          className="max-h-40 min-h-10 flex-1 resize-none"
        />
        <Button
          type="button"
          onClick={submit}
          disabled={disabled || value.trim().length === 0}
          aria-label="Отправить сообщение"
          className="size-10 shrink-0 p-0"
        >
          <SendHorizontal className="size-4" aria-hidden />
        </Button>
      </div>
    </div>
  );
}
