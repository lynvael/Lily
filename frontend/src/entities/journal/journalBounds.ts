import type { JournalBounds } from "../../shared/api/backend";

export const JOURNAL_BOUNDS_STORAGE_KEY = "lily.journal.bounds";
export const JOURNAL_MIN_WIDTH = 640;
export const JOURNAL_MIN_HEIGHT = 420;
export const JOURNAL_DEFAULT_WIDTH = 1040;
export const JOURNAL_DEFAULT_HEIGHT = 720;

interface ScreenLimits {
  width: number;
  height: number;
}

function readScreenLimits(): ScreenLimits | null {
  if (typeof window === "undefined" || !window.screen) {
    return null;
  }
  const width = window.screen.availWidth;
  const height = window.screen.availHeight;
  if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) {
    return null;
  }
  return { width, height };
}

export function clampJournalBounds(
  bounds: Partial<JournalBounds>,
  screen: ScreenLimits | null = readScreenLimits(),
): JournalBounds {
  const rawWidth = typeof bounds.width === "number" && Number.isFinite(bounds.width) ? bounds.width : JOURNAL_DEFAULT_WIDTH;
  const rawHeight = typeof bounds.height === "number" && Number.isFinite(bounds.height) ? bounds.height : JOURNAL_DEFAULT_HEIGHT;
  let width = Math.max(JOURNAL_MIN_WIDTH, Math.round(rawWidth));
  let height = Math.max(JOURNAL_MIN_HEIGHT, Math.round(rawHeight));
  if (screen) {
    width = Math.min(width, Math.max(JOURNAL_MIN_WIDTH, Math.floor(screen.width)));
    height = Math.min(height, Math.max(JOURNAL_MIN_HEIGHT, Math.floor(screen.height)));
  }
  const x = typeof bounds.x === "number" && Number.isFinite(bounds.x) ? Math.round(bounds.x) : 0;
  const y = typeof bounds.y === "number" && Number.isFinite(bounds.y) ? Math.round(bounds.y) : 0;
  return { width, height, x, y };
}

/** Reads the remembered journal window bounds (clamped); undefined → backend default. */
export function readJournalBounds(): JournalBounds | undefined {
  if (typeof window === "undefined") {
    return undefined;
  }
  function readStoredBounds(): string | null {
    try {
      return window.localStorage.getItem(JOURNAL_BOUNDS_STORAGE_KEY);
    } catch {
      return null;
    }
  }
  const raw = readStoredBounds();
  if (!raw) {
    return undefined;
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return undefined;
  }
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
    return undefined;
  }
  const candidate = parsed as Record<string, unknown>;
  if (
    typeof candidate.width !== "number" ||
    typeof candidate.height !== "number" ||
    typeof candidate.x !== "number" ||
    typeof candidate.y !== "number" ||
    !Number.isFinite(candidate.width) ||
    !Number.isFinite(candidate.height) ||
    !Number.isFinite(candidate.x) ||
    !Number.isFinite(candidate.y)
  ) {
    return undefined;
  }
  return clampJournalBounds({
    width: candidate.width,
    height: candidate.height,
    x: candidate.x,
    y: candidate.y,
  });
}

export function writeJournalBounds(bounds: JournalBounds): void {
  if (typeof window === "undefined") {
    return;
  }
  try {
    const clamped = clampJournalBounds(bounds);
    window.localStorage.setItem(JOURNAL_BOUNDS_STORAGE_KEY, JSON.stringify(clamped));
  } catch {
    // Storage unavailable (private mode); bounds are best-effort.
  }
}
