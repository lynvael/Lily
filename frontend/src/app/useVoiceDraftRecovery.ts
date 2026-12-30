import { useEffect } from "react";
import { useChatStore } from "../entities/conversation";
import { useVoiceStore } from "../entities/voice";
import { recoverReadyVoiceDraft } from "./voiceDraftRecovery";

/** App-level recovery: survives Chat/Composer remounts and runs on Settings too. */
export function useVoiceDraftRecovery(): void {
  const draft = useVoiceStore((state) => state.draft);
  const dismissVoiceDraft = useVoiceStore((state) => state.dismissVoiceDraft);

  useEffect(() => {
    void recoverReadyVoiceDraft(
      draft,
      (recovered) => useChatStore.getState().applyRecoveredVoiceDraft(recovered),
      dismissVoiceDraft,
    );
  }, [draft, dismissVoiceDraft]);
}
