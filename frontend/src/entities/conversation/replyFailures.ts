import { extractDiagnostic } from "../../shared/lib/uiFailure.ts";

/** Session-only reply diagnostics keyed by the stable assistant message id. */
export type ReplyFailures = Record<string, string>;

export function recordReplyFailure(
  failures: ReplyFailures,
  messageId: string,
  error: unknown,
): ReplyFailures {
  if (!messageId) {
    return failures;
  }
  const diagnostic = extractDiagnostic(error);
  if (diagnostic === undefined) {
    if (!(messageId in failures)) {
      return failures;
    }
    const next = { ...failures };
    delete next[messageId];
    return next;
  }
  if (failures[messageId] === diagnostic) {
    return failures;
  }
  return { ...failures, [messageId]: diagnostic };
}
