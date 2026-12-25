import { Clipboard } from "@wailsio/runtime";

/** Copies text to the clipboard via the web API, falling back to Wails Clipboard. */
export async function copyTextToClipboard(text: string): Promise<void> {
  if (typeof navigator !== "undefined" && navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text);
      return;
    } catch {
      // Fall back to the Wails runtime clipboard (webview permission differences).
    }
  }
  await Clipboard.SetText(text);
}
