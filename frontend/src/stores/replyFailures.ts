import { extractDiagnostic } from "../lib/uiFailure.ts";

export interface ReplyFailureEntry {
  conversationId: string;
  diagnostic: string;
}

/** Session-only reply diagnostics keyed by the stable assistant message id. */
export type ReplyFailures = Record<string, ReplyFailureEntry>;

export function recordReplyFailure(
  failures: ReplyFailures,
  messageId: string,
  conversationId: string,
  error: unknown,
): ReplyFailures {
  if (!messageId) {
    return failures;
  }
  const diagnostic = extractDiagnostic(error);
  const existing = failures[messageId];
  if (diagnostic === undefined) {
    if (!existing) {
      return failures;
    }
    const next = { ...failures };
    delete next[messageId];
    return next;
  }
  if (
    existing &&
    existing.conversationId === conversationId &&
    existing.diagnostic === diagnostic
  ) {
    return failures;
  }
  return {
    ...failures,
    [messageId]: { conversationId, diagnostic },
  };
}

export function removeConversationReplyFailures(
  failures: ReplyFailures,
  conversationId: string,
): ReplyFailures {
  let changed = false;
  const next: ReplyFailures = {};
  for (const [messageId, entry] of Object.entries(failures)) {
    if (entry.conversationId === conversationId) {
      changed = true;
    } else {
      next[messageId] = entry;
    }
  }
  return changed ? next : failures;
}

export interface ReplyFailureMove {
  originId: string;
  destinationId: string;
  movedMessageIds: ReadonlySet<string>;
  originDeleted: boolean;
}

export function transferReplyFailures(
  failures: ReplyFailures,
  move: ReplyFailureMove,
): ReplyFailures {
  if (move.originId === "" || move.originId === move.destinationId) {
    return failures;
  }
  let changed = false;
  const next: ReplyFailures = {};
  for (const [messageId, entry] of Object.entries(failures)) {
    if (entry.conversationId !== move.originId) {
      next[messageId] = entry;
      continue;
    }
    if (move.movedMessageIds.has(messageId)) {
      next[messageId] = { ...entry, conversationId: move.destinationId };
      changed = true;
      continue;
    }
    if (move.originDeleted) {
      changed = true;
      continue;
    }
    next[messageId] = entry;
  }
  return changed ? next : failures;
}

/** Stable message ids carried by an exchange-move notification. */
export function movedReplyMessageIds(event: {
  messageId?: string;
  userMessageIds?: readonly string[];
  messages?: readonly { id: string }[];
}): string[] {
  const ids = new Set<string>();
  if (event.messageId) {
    ids.add(event.messageId);
  }
  for (const id of event.userMessageIds ?? []) {
    if (id) {
      ids.add(id);
    }
  }
  for (const message of event.messages ?? []) {
    if (message.id) {
      ids.add(message.id);
    }
  }
  return [...ids];
}
