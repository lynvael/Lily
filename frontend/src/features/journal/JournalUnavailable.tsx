import { ErrorNotice } from "../../components/common/ErrorNotice";

interface JournalUnavailableProps {
  error: string;
  onRetry: () => void;
}

/** Full-window fallback when the Journal backend cannot be reached. */
export function JournalUnavailable({ error, onRetry }: JournalUnavailableProps) {
  return (
    <main className="flex min-h-screen items-center justify-center p-6">
      <div className="w-full max-w-lg space-y-3 text-center">
        <h1 className="text-lg font-semibold">Journal unavailable</h1>
        <ErrorNotice
          operation="journal.init"
          diagnostic={error}
          onRetry={onRetry}
          className="text-left"
        />
        <p className="text-xs text-muted-foreground">The main Lily window is still usable.</p>
      </div>
    </main>
  );
}
