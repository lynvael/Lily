import { useEffect } from "react";
import { Window } from "@wailsio/runtime";
import type { JournalBounds } from "../../shared/api/backend";
import { clampJournalBounds, writeJournalBounds } from "../../entities/journal";

function hasWailsRuntime(): boolean {
  if (typeof window === "undefined") {
    return false;
  }
  const candidate = window as unknown as { wails?: { invokeAsync?: unknown } };
  return typeof candidate.wails?.invokeAsync === "function";
}

function fallbackBounds(): JournalBounds | null {
  if (typeof window === "undefined") {
    return null;
  }
  const width = window.outerWidth || document.documentElement.clientWidth;
  const height = window.outerHeight || document.documentElement.clientHeight;
  if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) {
    return null;
  }
  const x = Number.isFinite(window.screenX) ? window.screenX : 0;
  const y = Number.isFinite(window.screenY) ? window.screenY : 0;
  return clampJournalBounds({ width, height, x, y });
}

async function readLiveWindowBounds(): Promise<JournalBounds | null> {
  if (hasWailsRuntime()) {
    try {
      const [size, position] = await Promise.all([Window.Size(), Window.Position()]);
      if (
        size &&
        position &&
        Number.isFinite(size.width) &&
        Number.isFinite(size.height) &&
        size.width > 0 &&
        size.height > 0
      ) {
        return clampJournalBounds({
          width: size.width,
          height: size.height,
          x: position.x,
          y: position.y,
        });
      }
    } catch {
      // Fall back to the DOM window geometry below.
    }
  }
  return fallbackBounds();
}

const BOUNDS_WRITE_DEBOUNCE_MS = 300;

/** Last geometry read from the native window; used to flush on unload. */
let lastKnownBounds: JournalBounds | null = null;

/**
 * Persists the Journal window's size/position to localStorage
 * (`lily.journal.bounds`) for the main window's openJournal(bounds) call.
 * Debounced on resize/move-adjacent events (resize, focus, blur) and flushed
 * on unload.
 */
export function useJournalWindowBounds(): void {
  useEffect(() => {
    let disposed = false;
    let timer: ReturnType<typeof setTimeout> | null = null;

    const persist = (): void => {
      void readLiveWindowBounds().then((bounds) => {
        if (!disposed && bounds) {
          lastKnownBounds = bounds;
          writeJournalBounds(bounds);
        }
      });
    };
    const schedule = (): void => {
      if (timer !== null) {
        clearTimeout(timer);
      }
      timer = setTimeout(() => {
        timer = null;
        persist();
      }, BOUNDS_WRITE_DEBOUNCE_MS);
    };
    const flushOnUnload = (): void => {
      const bounds = lastKnownBounds ?? fallbackBounds();
      if (bounds) {
        writeJournalBounds(bounds);
      }
    };

    persist();
    window.addEventListener("resize", schedule);
    window.addEventListener("focus", schedule);
    window.addEventListener("blur", schedule);
    window.addEventListener("beforeunload", flushOnUnload);

    return () => {
      disposed = true;
      if (timer !== null) {
        clearTimeout(timer);
      }
      window.removeEventListener("resize", schedule);
      window.removeEventListener("focus", schedule);
      window.removeEventListener("blur", schedule);
      window.removeEventListener("beforeunload", flushOnUnload);
    };
  }, []);
}
