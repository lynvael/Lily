import { X } from "lucide-react";
import { useChatStore } from "../../stores/chatStore";

export function ErrorBanner() {
  const error = useChatStore((state) => state.error);
  const dismissError = useChatStore((state) => state.dismissError);

  if (!error) {
    return null;
  }

  return (
    <div
      role="alert"
      className="mx-6 mt-3 flex items-start justify-between gap-3 rounded-md border border-destructive/40 bg-destructive/10 px-4 py-2.5 text-sm text-foreground"
    >
      <span className="min-w-0 break-words">{error}</span>
      <button
        type="button"
        aria-label="Закрыть ошибку"
        onClick={dismissError}
        className="shrink-0 rounded p-0.5 text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <X className="size-4" aria-hidden />
      </button>
    </div>
  );
}
