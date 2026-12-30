import { useCallback, useEffect, useRef, useState } from "react";
import { Loader2 } from "lucide-react";
import { getBackend, type JournalInfo, type RecordingLevel } from "../../shared/api/backend";
import { errorMessage } from "../../shared/lib/utils";
import { JournalUnavailable } from "./JournalUnavailable";
import { JournalView } from "./JournalView";
import { useJournalWindowBounds } from "./useJournalWindowBounds";

const THEME_STORAGE_KEY = "lily.theme";

function storedThemeIsDark(): boolean {
  try {
    return localStorage.getItem(THEME_STORAGE_KEY) !== "light";
  } catch {
    return true;
  }
}

/** Applies the stored theme and follows changes made in the main window. */
function useJournalThemeSync(): void {
  useEffect(() => {
    const apply = (): void => {
      document.documentElement.classList.toggle("dark", storedThemeIsDark());
    };
    apply();
    const onStorage = (event: StorageEvent): void => {
      if (event.key === null || event.key === THEME_STORAGE_KEY) {
        apply();
      }
    };
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, []);
}

export function JournalApp() {
  const [info, setInfo] = useState<JournalInfo | null>(null);
  const [bootError, setBootError] = useState<string | null>(null);
  const hasInfoRef = useRef(false);

  useJournalThemeSync();
  useJournalWindowBounds();

  useEffect(() => {
    let cancelled = false;
    const refresh = (): void => {
      getBackend()
        .getJournalInfo()
        .then(
          (next) => {
            if (cancelled) {
              return;
            }
            hasInfoRef.current = true;
            setInfo(next);
            setBootError(null);
          },
          (error: unknown) => {
            if (cancelled || hasInfoRef.current) {
              return;
            }
            setBootError(errorMessage(error));
          },
        );
    };
    refresh();
    window.addEventListener("focus", refresh);
    return () => {
      cancelled = true;
      window.removeEventListener("focus", refresh);
    };
  }, []);

  const refreshInfo = useCallback((): void => {
    getBackend()
      .getJournalInfo()
      .then(
        (next) => {
          hasInfoRef.current = true;
          setInfo(next);
          setBootError(null);
        },
        (error: unknown) => {
          if (!hasInfoRef.current) {
            setBootError(errorMessage(error));
          }
        },
      );
  }, []);

  const retryInit = useCallback((): void => {
    setBootError(null);
    refreshInfo();
  }, [refreshInfo]);

  const handleRecordingLevelSaved = useCallback((level: RecordingLevel): void => {
    setInfo((previous) => (previous ? { ...previous, recordingLevel: level } : previous));
  }, []);

  if (bootError !== null) {
    return <JournalUnavailable error={bootError} onRetry={retryInit} />;
  }

  if (info === null) {
    return (
      <main
        role="status"
        className="flex min-h-screen items-center justify-center gap-2 p-6 text-sm text-muted-foreground"
      >
        <Loader2 className="size-4 animate-spin" aria-hidden />
        Loading journal…
      </main>
    );
  }

  return (
    <JournalView
      info={info}
      onRecordingLevelSaved={handleRecordingLevelSaved}
      onRefreshInfo={refreshInfo}
    />
  );
}
