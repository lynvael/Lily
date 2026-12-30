import type { VoiceDraft } from "../shared/api/backend";

export interface RecoverableVoiceDraftInput {
  version: number;
  text: string;
  error?: string;
}

/**
 * Drains a recoverable draft once pending fragments are done: the typed-draft
 * merge is idempotent per version, while dismissal is retried on every ready
 * snapshot so a failed RPC can be repeated without duplicating the text.
 */
export function recoverReadyVoiceDraft(
  draft: VoiceDraft,
  applyRecovered: (draft: RecoverableVoiceDraftInput) => boolean,
  dismiss: () => Promise<void>,
): Promise<void> | null {
  if (draft.status !== "recoverable" || draft.pendingFragments !== 0) {
    return null;
  }
  applyRecovered({
    version: draft.version,
    text: draft.text,
    ...(draft.error ? { error: draft.error } : {}),
  });
  return Promise.resolve(dismiss()).catch(() => undefined);
}
