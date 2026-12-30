/** Restores failed text into the single draft only when no newer draft exists. */
export function restoreDraftText(current: string, failedText: string): string {
  if (failedText === "" || current !== "") {
    return current;
  }
  return failedText;
}

/**
 * Appends recovered voice text to the typed draft without overwriting it;
 * an empty typed draft becomes the recovered text.
 */
export function mergeRecoveredText(current: string, recovered: string): string {
  const text = recovered.trim();
  if (text === "") {
    return current;
  }
  if (current.trim() === "") {
    return text;
  }
  if (/\s$/.test(current)) {
    return `${current}${text}`;
  }
  return `${current} ${text}`;
}

export interface RecoveredVoiceDraft {
  version: number;
  text: string;
  error?: string;
}

export interface VoiceRecoveryPlan {
  mergeText: string;
  notice: string | null;
}

/** Plans one recovery per draft version; a repeated version or snapshot is ignored. */
export function planVoiceDraftRecovery(
  handledVersion: number,
  currentNotice: string | null,
  draft: RecoveredVoiceDraft,
): VoiceRecoveryPlan | null {
  if (draft.version <= handledVersion) {
    return null;
  }
  const error = draft.error?.trim() ?? "";
  return {
    mergeText: draft.text,
    notice: error !== "" ? error : currentNotice,
  };
}
