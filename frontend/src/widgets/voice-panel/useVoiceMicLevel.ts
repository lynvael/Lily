import { useEffect } from "react";
import { getBackend } from "../../shared/api/backend";
import { useVoiceStore } from "../../entities/voice";

let activeMeters = 0;
let unsubscribe: (() => void) | null = null;

/** Subscribes to voice.micLevel only while a small meter component is mounted. */
export function useVoiceMicLevelEvents(): void {
  useEffect(() => {
    if (activeMeters === 0) {
      useVoiceStore.setState({
        micLevel: 0,
        micInputDbfs: null,
        micProcessed: null,
        monitorError: null,
      });
      unsubscribe = getBackend().onVoiceMicLevel((event) => {
        useVoiceStore.getState().applyMicLevel(event);
      });
    }
    activeMeters += 1;
    return () => {
      activeMeters -= 1;
      if (activeMeters === 0) {
        unsubscribe?.();
        unsubscribe = null;
      }
    };
  }, []);
}
