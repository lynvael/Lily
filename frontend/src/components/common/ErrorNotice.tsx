import type { Ref } from "react";
import { LoaderCircle, X } from "lucide-react";
import { cn } from "cn";
import { Button } from "../ui/button";
import {
  explainFailure,
  extractDiagnostic,
  type FailureOperation,
} from "../../lib/uiFailure";

export interface ErrorNoticeProps {
  operation: FailureOperation;
  diagnostic?: string;
  onRetry?: () => void;
  retryRef?: Ref<HTMLButtonElement>;
  retrying?: boolean;
  onDismiss?: () => void;
  /** Use "none" when an ancestor is already a live region, such as role="log" or role="status". */
  role?: "alert" | "status" | "none";
  className?: string;
}

export function ErrorNotice({
  operation,
  diagnostic,
  onRetry,
  retryRef,
  retrying = false,
  onDismiss,
  role = "alert",
  className,
}: ErrorNoticeProps) {
  const copy = explainFailure({ operation, diagnostic });
  const detail = extractDiagnostic(diagnostic);
  const hasActions = onRetry !== undefined || onDismiss !== undefined;

  return (
    <div
      role={role === "none" ? undefined : role}
      className={cn(
        "flex items-start justify-between gap-3 rounded-md border border-destructive/40 bg-destructive/10 px-4 py-2.5 text-sm text-foreground",
        className,
      )}
    >
      <div className="min-w-0 flex-1 space-y-2">
        <p className="break-words">
          {copy.explanation} {copy.action}
        </p>
        {detail !== undefined && (
          <details className="text-xs text-muted-foreground">
            <summary className="w-fit cursor-pointer select-none rounded-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
              Details
            </summary>
            <pre className="mt-2 max-h-48 overflow-y-auto rounded-md border border-border/60 bg-background/60 p-2 font-mono text-xs break-words whitespace-pre-wrap text-foreground">
              {detail}
            </pre>
          </details>
        )}
      </div>
      {hasActions && (
        <div className="flex shrink-0 items-start gap-1.5">
          {onRetry !== undefined && (
            <Button
              ref={retryRef}
              type="button"
              variant="outline"
              size="sm"
              onClick={onRetry}
              disabled={retrying}
              aria-busy={retrying || undefined}
            >
              {retrying && <LoaderCircle className="size-3.5 animate-spin" aria-hidden />}
              {retrying ? "Retrying…" : "Retry"}
            </Button>
          )}
          {onDismiss !== undefined && (
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label="Dismiss error"
              title="Dismiss error"
              onClick={onDismiss}
            >
              <X aria-hidden />
            </Button>
          )}
        </div>
      )}
    </div>
  );
}
