export const MAX_CONVERSATION_TITLE_LENGTH = 200;

export type ConversationTitleFailure = "empty" | "too-long";

export type ConversationTitleValidation =
  | { ok: true; title: string }
  | { ok: false; reason: ConversationTitleFailure; message: string };

export function countRunes(text: string): number {
  return [...text].length;
}

export function validateConversationTitle(raw: string): ConversationTitleValidation {
  const title = raw.trim();
  if (title === "") {
    return { ok: false, reason: "empty", message: "Title cannot be empty." };
  }
  if (countRunes(title) > MAX_CONVERSATION_TITLE_LENGTH) {
    return {
      ok: false,
      reason: "too-long",
      message: `Title must be ${MAX_CONVERSATION_TITLE_LENGTH} characters or fewer.`,
    };
  }
  return { ok: true, title };
}
