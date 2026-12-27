import { createChatVoiceCoordinator } from "./chatVoiceCoordinator";
import { useVoiceStore } from "./voiceStore";

export const chatVoice = createChatVoiceCoordinator({
  snapshot: () => {
    const state = useVoiceStore.getState();
    return {
      busy: state.busy,
      micActive: state.micDesired || state.micEnabled,
      micDesired: state.micDesired,
      conversationId: state.conversationId,
      desiredConversationId: state.desiredConversationId,
    };
  },
  guardConversationTarget: (conversationId) =>
    useVoiceStore.getState().guardConversationTarget(conversationId),
  disableMic: () => useVoiceStore.getState().disableMic(),
});
