import { Mic, MicOff } from "lucide-react";
import { Button } from "../../components/ui/button";
import { cn } from "cn";
import { useChatStore } from "../../stores/chatStore";
import { useVoiceStore } from "../../stores/voiceStore";

/**
 * Single activation point for voice: EnableMic(activeConversationID) / DisableMic().
 * Mic off never cancels Lily's reply or playback (backend semantics).
 */
export function MicButton() {
  const available = useVoiceStore((state) => state.available);
  const micEnabled = useVoiceStore((state) => state.micEnabled);
  const busy = useVoiceStore((state) => state.busy);
  const loading = useVoiceStore((state) => state.loading);
  const error = useVoiceStore((state) => state.error);
  const enableMic = useVoiceStore((state) => state.enableMic);
  const disableMic = useVoiceStore((state) => state.disableMic);
  const activeConversationId = useChatStore((state) => state.activeConversationId);

  const disabled = !available || busy || loading || (!micEnabled && !activeConversationId);

  const label = micEnabled ? "Turn microphone off" : "Turn microphone on";
  const title = !available
    ? error
      ? `Voice is unavailable: ${error}`
      : "Voice is unavailable in this build"
    : !activeConversationId && !micEnabled
      ? "Select or create a conversation first"
      : label;

  const toggle = (): void => {
    if (disabled) {
      return;
    }
    if (micEnabled) {
      void disableMic();
    } else if (activeConversationId) {
      void enableMic(activeConversationId);
    }
  };

  return (
    <Button
      type="button"
      variant={micEnabled ? "default" : "outline"}
      size="icon"
      onClick={toggle}
      disabled={disabled}
      aria-pressed={micEnabled}
      aria-label={label}
      title={title}
      className={cn("size-10 shrink-0 p-0", micEnabled && "ring-2 ring-primary/40")}
    >
      {micEnabled ? (
        <Mic className="size-4" aria-hidden />
      ) : (
        <MicOff className="size-4" aria-hidden />
      )}
    </Button>
  );
}
