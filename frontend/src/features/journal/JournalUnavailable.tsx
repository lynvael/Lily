import { Button } from "../../components/ui/button";

interface JournalUnavailableProps {
  error: string;
}

/** Full-window fallback when the Journal backend cannot be reached. */
export function JournalUnavailable({ error }: JournalUnavailableProps) {
  return (
    <main className="flex min-h-screen items-center justify-center p-6">
      <div className="max-w-md space-y-3 text-center">
        <h1 className="text-lg font-semibold">Journal unavailable</h1>
        <p className="break-words text-sm text-muted-foreground">{error}</p>
        <Button type="button" variant="outline" onClick={() => window.location.reload()}>
          Retry
        </Button>
        <p className="text-xs text-muted-foreground">The main Lily window is still usable.</p>
      </div>
    </main>
  );
}
