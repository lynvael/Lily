import { useState } from "react";
import { Brain, ChevronDown } from "lucide-react";
import { cn } from "cn";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "../../components/ui/collapsible";

export function ReasoningBlock({
  reasoning,
  streaming,
}: {
  reasoning: string;
  streaming: boolean;
}) {
  // null = follow the automatic state (open while streaming, collapsed when settled).
  const [userOpen, setUserOpen] = useState<boolean | null>(null);

  if (reasoning === "") {
    return null;
  }

  const open = userOpen ?? streaming;
  const handleOpenChange = (next: boolean): void => {
    setUserOpen(next);
  };

  return (
    <Collapsible open={open} onOpenChange={handleOpenChange} className="w-full max-w-[85%]">
      <div
        className="rounded-2xl rounded-bl-sm border border-border bg-background/50"
        aria-live="off"
      >
        <CollapsibleTrigger
          type="button"
          className="flex w-full items-center gap-2 rounded-2xl rounded-bl-sm px-3 py-2 text-xs text-muted-foreground transition-colors hover:bg-accent/50 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset focus-visible:outline-none"
        >
          <Brain className="size-3.5 shrink-0" aria-hidden />
          <span className="font-medium">{streaming ? "Thinking…" : "Thought process"}</span>
          {streaming && (
            <span
              className="streaming-dot size-1.5 shrink-0 rounded-full bg-current motion-reduce:animate-none"
              aria-hidden
            />
          )}
          <ChevronDown
            className={cn(
              "ml-auto size-3.5 shrink-0 transition-transform duration-150 motion-reduce:transition-none",
              open && "rotate-180",
            )}
            aria-hidden
          />
        </CollapsibleTrigger>
        <CollapsibleContent>
          <div
            role="region"
            aria-label="Reasoning"
            className="max-h-64 overflow-y-auto border-t border-border/60 px-3 py-2 text-xs leading-relaxed whitespace-pre-wrap text-muted-foreground"
          >
            {reasoning}
          </div>
        </CollapsibleContent>
      </div>
    </Collapsible>
  );
}
