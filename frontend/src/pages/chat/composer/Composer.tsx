import {
  useId,
  useLayoutEffect,
  useRef,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import { SendHorizontal, X } from "lucide-react";
import { Button } from "../../../shared/ui/button";
import { Textarea } from "../../../shared/ui/textarea";
import { useChatStore } from "../../../entities/conversation";
import { useSettingsStore } from "../../../entities/settings";
import { hasVisibleVoiceDraft, useVoiceStore } from "../../../entities/voice";
import { ContextIndicator } from "./ContextIndicator";
import { useLlmProfileSelector } from "./useLlmProfileSelector";

const MAX_TEXTAREA_HEIGHT = 160;

export function Composer({ voiceControl }: { voiceControl: ReactNode }) {
  const sending = useChatStore((state) => state.sending);
  const streaming = useChatStore((state) => state.streamingMessageId !== null);
  const messagesLoaded = useChatStore((state) => state.messagesLoaded);
  const loadingMessages = useChatStore((state) => state.loadingMessages);
  const historyFetching = useChatStore((state) => state.historyFetching);
  const historyError = useChatStore((state) => state.historyError);
  const value = useChatStore((state) => state.draft);
  const setDraft = useChatStore((state) => state.setDraft);
  const restoreDraft = useChatStore((state) => state.restoreDraft);
  const sendMessage = useChatStore((state) => state.sendMessage);
  const voiceRecoveryNotice = useChatStore((state) => state.voiceRecoveryNotice);
  const dismissVoiceRecoveryNotice = useChatStore(
    (state) => state.dismissVoiceRecoveryNotice,
  );
  const voiceDraft = useVoiceStore((state) => state.draft);
  const dismissVoiceDraft = useVoiceStore((state) => state.dismissVoiceDraft);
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

  const historyReady = messagesLoaded;
  const submit = (): void => {
    const text = value.trim();
    if (
      !text ||
      sending ||
      streaming ||
      !historyReady ||
      profileSwitching
    ) {
      return;
    }
    setDraft("");
    void sendMessage(text).then((accepted) => {
      if (!accepted) {
        restoreDraft(text);
      }
    });
  };

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>): void => {
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      submit();
    }
  };

  const disabled = !historyReady || sending || streaming;
  const placeholder = !messagesLoaded
    ? loadingMessages || historyFetching || !historyError
      ? "Loading dialogue…"
      : "Dialogue history failed to load — retry to send"
    : streaming
      ? "Lily is typing — wait for the reply or stop generation"
      : "Write a message… (Enter to send, Shift+Enter for a new line)";

  const showVoiceDraft = hasVisibleVoiceDraft(voiceDraft);
  const voiceDraftAwaitingDecision =
    voiceDraft.status === "transcribing" && voiceDraft.pendingFragments === 0;
  const voiceDraftWaiting =
    (voiceDraft.status === "transcribing" && voiceDraft.pendingFragments > 0) ||
    (voiceDraft.status === "recoverable" && voiceDraft.pendingFragments > 0);
  const voiceDraftPlaceholder = voiceDraftAwaitingDecision
    ? "Deciding how to respond…"
    : voiceDraftWaiting
      ? "Waiting for transcription…"
      : "Listening…";

  return (
    <div className="border-t px-6 py-4">
      {voiceRecoveryNotice !== null && (
        <div
          role="status"
          className="mb-2 flex items-start justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm"
        >
          <p className="min-w-0 break-words">
            Dictation stopped: {voiceRecoveryNotice}. Recovered text was added to your
            message for manual sending.
          </p>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            onClick={dismissVoiceRecoveryNotice}
            aria-label="Dismiss dictation notice"
            title="Dismiss dictation notice"
          >
            <X className="size-3.5" aria-hidden />
          </Button>
        </div>
      )}
      <div className="rounded-2xl border border-input bg-background shadow-xs transition-[color,box-shadow] focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/50 dark:bg-input/30">
        {showVoiceDraft && (
          <div
            role="group"
            aria-label="Voice draft (read-only)"
            className="flex flex-col gap-1 border-b border-input/60 px-3 py-2"
          >
            <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-muted-foreground">
              <span className="font-medium text-foreground">Voice draft</span>
              <span>Read-only</span>
              {voiceDraft.status === "recoverable" && (
                <span>Not sent automatically</span>
              )}
              {voiceDraft.error && (
                <span className="text-destructive">{voiceDraft.error}</span>
              )}
              {voiceDraft.status === "recoverable" &&
                voiceDraft.pendingFragments === 0 && (
                  <Button
                    type="button"
                    variant="outline"
                    size="xs"
                    onClick={() => void dismissVoiceDraft()}
                    aria-label="Dismiss recovered voice draft"
                    className="ml-auto h-6 px-2 text-xs"
                  >
                    Dismiss
                  </Button>
                )}
            </div>
            <p className="max-h-24 overflow-y-auto text-sm whitespace-pre-wrap break-words">
              {voiceDraft.text !== "" ? voiceDraft.text : voiceDraftPlaceholder}
            </p>
          </div>
        )}
        <div className="flex items-end gap-1.5 p-1.5">
          <Textarea
            id="chat-composer"
            ref={textareaRef}
            value={value}
            onChange={(event) => setDraft(event.target.value)}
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
