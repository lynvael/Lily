import { Browser } from "@wailsio/runtime";

const SAFE_SCHEME = /^(?:https?:\/\/|mailto:)[^\s]+$/i;

/** Allowlist for external links: http(s) and mailto only. */
export function isSafeHref(href: string): boolean {
  const value = href.trim();
  if (!SAFE_SCHEME.test(value)) {
    return false;
  }
  for (let index = 0; index < value.length; index += 1) {
    const code = value.charCodeAt(index);
    if (code <= 0x20 || code === 0x7f) {
      return false;
    }
  }
  return true;
}

interface WailsWindow {
  _wails?: { environment?: unknown };
}

function hasWailsRuntime(): boolean {
  if (typeof window === "undefined") {
    return false;
  }
  const environment = (window as unknown as WailsWindow)._wails?.environment;
  return typeof environment === "object" && environment !== null;
}

/**
 * Opens an allowlisted URL outside the webview. In browser/mock dev there is no
 * Wails runtime, so a new window opens instead of navigating the current page.
 */
export function openExternal(url: string): void {
  const href = url.trim();
  if (!isSafeHref(href)) {
    return;
  }
  if (!hasWailsRuntime()) {
    window.open(href, "_blank", "noopener,noreferrer");
    return;
  }
  void Browser.OpenURL(href).catch(() => {
    window.open(href, "_blank", "noopener,noreferrer");
  });
}
