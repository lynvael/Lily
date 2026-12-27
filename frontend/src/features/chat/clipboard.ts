import { Clipboard } from "@wailsio/runtime";

export const COPY_FEEDBACK_MS = 1600;

export type CopyState = "idle" | "copied" | "failed";

/** Copies text via the web API, falling back to Wails Clipboard. */
export async function writeClipboard(text: string): Promise<boolean> {
  if (typeof navigator !== "undefined" && navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Fall back to the Wails clipboard (webview permission differences).
    }
  }
  try {
    await Clipboard.SetText(text);
    return true;
  } catch {
    return false;
  }
}
