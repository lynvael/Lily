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
  const micDesired = useVoiceStore((state) => state.micDesired);
  const busy = useVoiceStore((state) => state.busy);
  const loading = useVoiceStore((state) => state.loading);
  const statusError = useVoiceStore((state) => state.statusError);
  const enableMic = useVoiceStore((state) => state.enableMic);
  const disableMic = useVoiceStore((state) => state.disableMic);
  const activeConversationId = useChatStore((state) => state.activeConversationId);

  // Effective on state includes a pending enable so Off stays reachable while
  // capture is still opening; a pending disable keeps the button locked until
  // the backend acknowledges or fails.
  const micOn = micDesired || micEnabled;
  const disabled =
    !available ||
    loading ||
    (micOn ? !micDesired && busy : !activeConversationId || busy);

  const label = micOn ? "Turn microphone off" : "Turn microphone on";
  const title = !available
    ? statusError
      ? "Voice is unavailable"
      : "Voice is unavailable in this build"
    : !activeConversationId && !micOn
      ? "Select or create a conversation first"
      : label;

  const toggle = (): void => {
    if (disabled) {
      return;
    }
    if (micOn) {
      void disableMic();
    } else if (activeConversationId) {
      void enableMic(activeConversationId);
    }
  };

  return (
    <Button
      type="button"
      variant={micOn ? "default" : "outline"}
      size="icon"
      onClick={toggle}
      disabled={disabled}
      aria-pressed={micOn}
      aria-label={label}
      title={title}
      className={cn(
        "size-10 shrink-0 p-0 transition-transform active:scale-95 motion-reduce:transition-none motion-reduce:active:scale-100",
        micOn && "ring-2 ring-primary/40",
      )}
    >
      {micOn ? (
        <Mic className="size-4" aria-hidden />
      ) : (
        <MicOff className="size-4" aria-hidden />
      )}
    </Button>
  );
}
