import type { ConversationSummary } from "../lib/backend";

export interface PendingConversationRename {
  title: string;
  updatedAt: string;
}

export interface ConversationRenameReconciliation {
  conversations: ConversationSummary[];
  settledIds: string[];
}

export function applyConversationRename(
  conversations: ConversationSummary[],
  id: string,
  title: string,
  updatedAt: string,
): ConversationSummary[] {
  if (!conversations.some((conversation) => conversation.id === id)) {
    return conversations;
  }
  return conversations
    .map((conversation) =>
      conversation.id === id ? { ...conversation, title, updatedAt } : conversation,
    )
    .sort((left, right) => right.updatedAt.localeCompare(left.updatedAt));
}

/**
 * Re-applies locally completed renames over a list response that may predate
 * them, preserving unrelated newer list updates. A response already carrying
 * the renamed title settles the pending overlay.
 */
export function reconcileConversationRenames(
  conversations: ConversationSummary[],
  pending: ReadonlyMap<string, PendingConversationRename>,
): ConversationRenameReconciliation {
  let result = conversations;
  const settledIds: string[] = [];
  for (const [id, rename] of pending) {
    const current = result.find((conversation) => conversation.id === id);
    if (!current || current.title === rename.title) {
      settledIds.push(id);
      continue;
    }
    result = applyConversationRename(result, id, rename.title, rename.updatedAt);
  }
  return { conversations: result, settledIds };
}
