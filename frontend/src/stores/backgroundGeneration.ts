import type { ReplyEventDTO } from "../lib/backend";

export const GENERATING_REPLY_LABEL = "Generating reply";

type ReplyGenerationEvent = Pick<ReplyEventDTO, "kind" | "conversationId" | "messageId">;

function isTerminalReply(event: ReplyGenerationEvent): boolean {
  return event.kind === "done" || event.kind === "failed" || event.kind === "cancelled";
}

export function markGenerating(ids: string[], conversationId: string): string[] {
  if (conversationId === "" || ids.includes(conversationId)) {
    return ids;
  }
  return [...ids, conversationId];
}

export function clearGenerating(ids: string[], conversationId: string): string[] {
  if (!ids.includes(conversationId)) {
    return ids;
  }
  return ids.filter((id) => id !== conversationId);
}

export function applyReplyEventToGenerating(
  ids: string[],
  event: ReplyGenerationEvent,
): string[] {
  if (isTerminalReply(event)) {
    return clearGenerating(ids, event.conversationId);
  }
  return event.messageId === "" ? ids : markGenerating(ids, event.conversationId);
}

export function transferGenerating(
  ids: string[],
  originId: string,
  destinationId: string,
): string[] {
  if (originId === "" || originId === destinationId || !ids.includes(originId)) {
    return ids;
  }
  return markGenerating(clearGenerating(ids, originId), destinationId);
}

export function isGenerating(ids: string[], conversationId: string): boolean {
  return ids.includes(conversationId);
}

export function showGeneratingMarker(
  ids: string[],
  conversationId: string,
  activeConversationId: string | null,
): boolean {
  return conversationId !== activeConversationId && isGenerating(ids, conversationId);
}

function generationPhrase(
  ids: string[],
  titleOf: (id: string) => string | undefined,
  started: boolean,
): string {
  if (ids.length === 0) {
    return "";
  }
  if (ids.length === 1) {
    const title = titleOf(ids[0]);
    if (title !== undefined && title.trim() !== "") {
      return started ? `Generating reply in "${title}"` : `Reply finished in "${title}"`;
    }
    return started ? "Generating reply" : "Reply finished";
  }
  return started
    ? `Generating replies in ${ids.length} conversations`
    : `Replies finished in ${ids.length} conversations`;
}

export function describeGeneratingChange(
  previous: string[],
  next: string[],
  titleOf: (id: string) => string | undefined,
): string | null {
  const added = next.filter((id) => !previous.includes(id));
  const removed = previous.filter((id) => !next.includes(id));
  if (added.length === 0 && removed.length === 0) {
    return null;
  }
  return [
    generationPhrase(added, titleOf, true),
    generationPhrase(removed, titleOf, false),
  ]
    .filter((part) => part !== "")
    .join(". ");
}
