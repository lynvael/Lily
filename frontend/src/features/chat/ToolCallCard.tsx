import { useState } from "react";
import {
  Ban,
  CheckCircle2,
  ChevronDown,
  Loader2,
  MessageSquarePlus,
  Wrench,
  XCircle,
} from "lucide-react";
import { cn } from "cn";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "../../components/ui/collapsible";
import type { MessageToolCall, ToolCallStatus } from "../../lib/backend";
import { formatDurationMs, formatPrettyJson } from "./statsFormat";

function ToolIcon({ name }: { name: string }) {
  if (name === "create_conversation") {
    return <MessageSquarePlus className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />;
  }
  return <Wrench className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />;
}

const STATUS_LABELS: Record<ToolCallStatus, string> = {
  running: "Running",
  completed: "Completed",
  failed: "Failed",
  cancelled: "Cancelled",
};

function StatusIndicator({ status }: { status: ToolCallStatus }) {
  return (
    <span
      key={status}
      className="inline-flex items-center motion-safe:animate-fade-in"
      data-status={status}
    >
      {status === "running" && (
        <Loader2
          className="size-3.5 animate-spin text-muted-foreground motion-reduce:animate-none"
          aria-hidden
        />
      )}
      {status === "completed" && <CheckCircle2 className="size-3.5 text-primary" aria-hidden />}
      {status === "failed" && <XCircle className="size-3.5 text-destructive" aria-hidden />}
      {status === "cancelled" && <Ban className="size-3.5 text-muted-foreground" aria-hidden />}
      <span className="sr-only">{STATUS_LABELS[status]}</span>
    </span>
  );
}

function PayloadSection({ label, json }: { label: string; json: string }) {
  return (
    <div className="flex flex-col gap-1">
      <span className="text-[11px] font-medium tracking-wide text-muted-foreground uppercase">
        {label}
      </span>
      <pre className="max-h-48 overflow-auto rounded-md border border-border bg-background/60 p-2 font-mono text-xs leading-relaxed whitespace-pre-wrap break-all">
        {formatPrettyJson(json)}
      </pre>
    </div>
  );
}

export function ToolCallCard({ call }: { call: MessageToolCall }) {
  // null = automatic (open unless completed); a manual toggle overrides it.
  const [userOpen, setUserOpen] = useState<boolean | null>(null);
  const open = userOpen ?? call.status !== "completed";

  const handleOpenChange = (next: boolean): void => {
    setUserOpen(next);
  };

  const showDuration = call.status !== "running" || call.durationMs > 0;
  const result = call.result ?? "";

  return (
    <Collapsible open={open} onOpenChange={handleOpenChange} className="w-full max-w-[85%]">
      <div className="rounded-2xl rounded-bl-sm border border-border bg-background/50">
        <CollapsibleTrigger
          type="button"
          className="flex w-full items-center gap-2 rounded-2xl rounded-bl-sm px-3 py-2 text-xs transition-colors hover:bg-accent/50 focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset focus-visible:outline-none"
        >
          <ToolIcon name={call.name} />
          <span className="min-w-0 truncate font-mono text-xs text-foreground">
            {call.name || "tool"}
          </span>
          {showDuration && (
            <span className="shrink-0 text-muted-foreground tabular-nums">
              {formatDurationMs(call.durationMs)}
            </span>
          )}
          <span className="ml-auto flex shrink-0 items-center gap-2">
            <StatusIndicator status={call.status} />
            <ChevronDown
              className={cn(
                "size-3.5 shrink-0 text-muted-foreground transition-transform duration-150 motion-reduce:transition-none",
                open && "rotate-180",
              )}
              aria-hidden
            />
          </span>
        </CollapsibleTrigger>
        <CollapsibleContent>
          <div
            role="region"
            aria-label={`${call.name || "Tool"} call details`}
            className="flex flex-col gap-2 border-t border-border/60 px-3 py-2"
          >
            <PayloadSection label="Arguments" json={call.arguments} />
            {call.status === "running" ? (
              <p className="text-xs text-muted-foreground">Running…</p>
            ) : (
              result !== "" && <PayloadSection label="Result" json={result} />
            )}
            {call.truncated && <p className="text-xs text-warning">Tool payload truncated</p>}
          </div>
        </CollapsibleContent>
      </div>
    </Collapsible>
  );
}
