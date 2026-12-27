/** Voice state chat navigation needs; a narrow view over the voice store. */
export interface VoiceNavigationSnapshot {
  /** True while a microphone intent command is in flight. */
  busy: boolean;
  /** True while the microphone is enabled or desired on (pending open included). */
  micActive: boolean;
  /** Logical microphone intent; false while turning off or off. */
  micDesired: boolean;
  conversationId: string | null;
  desiredConversationId: string | null;
}

export interface VoiceNavigationSource {
  snapshot: () => VoiceNavigationSnapshot;
  guardConversationTarget: (conversationId: string) => Promise<boolean> | null;
  disableMic: () => Promise<boolean>;
}

export interface ChatVoiceCoordinator {
  /**
   * A requested guard skip is ignored while a mic intent is in flight, so
   * startup navigation still waits for the authoritative voice target.
   */
  shouldSkipGuard: (skipRequested: boolean) => boolean;
  guardConversationTarget: (conversationId: string) => Promise<boolean> | null;
  /**
   * After deleting a guarded/pending target, points the mic back at the
   * conversation active before the delete, or turns it off when none was active.
   */
  restoreDeletedTarget: (
    activeAtStart: string | null,
    deletedId: string,
  ) => Promise<boolean> | null;
  /**
   * After a failed restore, turns the mic off when it is active but targets
   * neither the active conversation nor anything else requested for it.
   */
  disableStrayMic: (activeAtStart: string | null) => Promise<boolean> | null;
  /** Turns the mic off when it is active; null when there is nothing to stop. */
  shutdownMic: () => Promise<boolean> | null;
  /**
   * Points an active mic from a moved origin to the new destination. Keeps a
   * newer explicit target and never turns the mic off.
   */
  transferConversationTarget: (
    originId: string,
    destinationId: string,
  ) => Promise<boolean> | null;
}

export function createChatVoiceCoordinator(
  source: VoiceNavigationSource,
): ChatVoiceCoordinator {
  return {
    shouldSkipGuard: (skipRequested) =>
      skipRequested && !source.snapshot().busy,

    guardConversationTarget: (conversationId) =>
      source.guardConversationTarget(conversationId),

    restoreDeletedTarget: (activeAtStart, deletedId) => {
      const snapshot = source.snapshot();
      if (activeAtStart && activeAtStart !== deletedId) {
        return snapshot.micActive
          ? source.guardConversationTarget(activeAtStart)
          : null;
      }
      if (!activeAtStart && snapshot.micActive) {
        return source.disableMic();
      }
      return null;
    },

    disableStrayMic: (activeAtStart) => {
      const snapshot = source.snapshot();
      if (
        snapshot.micActive &&
        snapshot.conversationId !== activeAtStart &&
        snapshot.desiredConversationId !== activeAtStart
      ) {
        return source.disableMic();
      }
      return null;
    },

    shutdownMic: () =>
      source.snapshot().micActive ? source.disableMic() : null,

    transferConversationTarget: (originId, destinationId) => {
      const snapshot = source.snapshot();
      if (!snapshot.micDesired) {
        return null;
      }
      if (
        snapshot.desiredConversationId !== null &&
        snapshot.desiredConversationId !== originId
      ) {
        return null;
      }
      return source.guardConversationTarget(destinationId);
    },
  };
}
