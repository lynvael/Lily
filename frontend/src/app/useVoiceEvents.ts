import { useEffect } from "react";
import { getBackend } from "../shared/api/backend";
import { useChatStore } from "../entities/conversation";
import { decisionReconcilesHistory, useVoiceStore } from "../entities/voice";

/**
 * Subscribes to voice.state / voice.draft / voice.transcript / voice.interruption.
 * Called once at App level so events are not lost when switching screens.
 * Mic level events are subscribed locally by the small meter components.
 * Transcripts update the voice store; chat messages come from history sync.
 */
export function useVoiceEvents(): void {
  useEffect(() => {
    const backend = getBackend();
    const offState = backend.onVoiceState((event) => {
      useVoiceStore.getState().applyStateEvent(event);
    });
    const offDraft = backend.onVoiceDraft((event) => {
      useVoiceStore.getState().applyVoiceDraft(event);
    });
    const offTranscript = backend.onVoiceTranscript((event) => {
      useChatStore.getState().applyVoiceTranscript(event);
      useVoiceStore.getState().applyTranscript(event);
    });
    const offInterruption = backend.onVoiceInterruption((event) => {
      useVoiceStore.getState().applyInterruption(event);
      if (decisionReconcilesHistory(event.decision)) {
        // Silence commits pending and current phrases without a new reply event.
        void useChatStore.getState().reconcileHistory();
      }
    });

    return () => {
      offState();
      offDraft();
      offTranscript();
      offInterruption();
    };
  }, []);
}
