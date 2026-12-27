export type ConversationDrafts = Record<string, string>;

export interface FailedSendSnapshot {
  conversationId: string;
  text: string;
  error: string;
}

export interface StoredFailedSend extends FailedSendSnapshot {
  /** True once the retained text was restored into the conversation's draft. */
  restored?: boolean;
}

export type FailedSendResolution =
  | { kind: "tombstoned"; drafts: ConversationDrafts }
  | { kind: "retained"; drafts: ConversationDrafts; failedSend: FailedSendSnapshot }
  | { kind: "active"; drafts: ConversationDrafts };

export function draftFor(
  drafts: ConversationDrafts,
  conversationId: string | null,
): string {
  return conversationId === null ? "" : (drafts[conversationId] ?? "");
}

export function setConversationDraft(
  drafts: ConversationDrafts,
  conversationId: string,
  text: string,
): ConversationDrafts {
  if (text === "") {
    if (!(conversationId in drafts)) {
      return drafts;
    }
    const next = { ...drafts };
    delete next[conversationId];
    return next;
  }
  if (drafts[conversationId] === text) {
    return drafts;
  }
  return { ...drafts, [conversationId]: text };
}

export function restoreConversationDraft(
  drafts: ConversationDrafts,
  conversationId: string,
  text: string,
): ConversationDrafts {
  if (text === "" || draftFor(drafts, conversationId) !== "") {
    return drafts;
  }
  return { ...drafts, [conversationId]: text };
}

export function removeConversationDraft(
  drafts: ConversationDrafts,
  conversationId: string,
): ConversationDrafts {
  if (!(conversationId in drafts)) {
    return drafts;
  }
  const next = { ...drafts };
  delete next[conversationId];
  return next;
}

export function restoreFailedSendOnActivation<T extends StoredFailedSend>(
  drafts: ConversationDrafts,
  failedSends: Record<string, T>,
  conversationId: string,
): { drafts: ConversationDrafts; failedSends: Record<string, T> } {
  const failure = failedSends[conversationId];
  if (!failure || failure.restored || draftFor(drafts, conversationId) !== "") {
    return { drafts, failedSends };
  }
  return {
    drafts: restoreConversationDraft(drafts, conversationId, failure.text),
    failedSends: {
      ...failedSends,
      [conversationId]: { ...failure, restored: true },
    },
  };
}

/**
 * Decides where a rejected send belongs: tombstoned conversations are discarded,
 * inactive ones are retained until return, and active ones restore into the
 * conversation's draft only when no newer draft exists.
 */
export function resolveFailedSend(input: {
  conversationId: string;
  text: string;
  error: string;
  activeConversationId: string | null;
  tombstoned: boolean;
  drafts: ConversationDrafts;
}): FailedSendResolution {
  if (input.tombstoned) {
    return { kind: "tombstoned", drafts: input.drafts };
  }
  if (input.activeConversationId !== input.conversationId) {
    return {
      kind: "retained",
      drafts: input.drafts,
      failedSend: {
        conversationId: input.conversationId,
        text: input.text,
        error: input.error,
      },
    };
  }
  return {
    kind: "active",
    drafts: restoreConversationDraft(
      input.drafts,
      input.conversationId,
      input.text,
    ),
  };
}
