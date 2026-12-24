import { useEffect } from "react";
import { getBackend } from "../../lib/backend";
import { useChatStore } from "../../stores/chatStore";
import { useVoiceStore } from "../../stores/voiceStore";

/**
 * Subscribes to voice.state / voice.transcript / voice.interruption / voice.micLevel.
 * Called once at App level so events are not lost when switching screens.
 */
export function useVoiceEvents(): void {
  useEffect(() => {
    const backend = getBackend();
    const offState = backend.onVoiceState((event) => {
      useVoiceStore.getState().applyStateEvent(event);
    });
    const offTranscript = backend.onVoiceTranscript((event) => {
      if (!event.conversationId) {
        return;
      }
      useChatStore.getState().applyVoiceTranscript(event);
      useVoiceStore.getState().applyTranscript(event);
    });
    const offInterruption = backend.onVoiceInterruption((event) => {
      useVoiceStore.getState().applyInterruption(event);
    });
    const offMicLevel = backend.onVoiceMicLevel((event) => {
      useVoiceStore.getState().applyMicLevel(event);
    });

    return () => {
      offState();
      offTranscript();
      offInterruption();
      offMicLevel();
    };
  }, []);
}
