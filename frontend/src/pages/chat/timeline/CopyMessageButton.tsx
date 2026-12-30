import { Check, Copy, X } from "lucide-react";
import { cn } from "cn";
import { useCopyFeedback } from "./useCopyFeedback";

export function CopyMessageButton({ text }: { text: string }) {
  const { copyState, copy } = useCopyFeedback();
  const copied = copyState === "copied";
  const failed = copyState === "failed";

  return (
    <div className="flex items-center gap-1">
      <button
        type="button"
        onClick={() => copy(text)}
        aria-label={failed ? "Copy failed, try again" : "Copy message"}
        title={failed ? "Copy failed" : "Copy message"}
        className={cn(
          "inline-flex items-center gap-1 rounded px-1 py-0.5 text-xs text-muted-foreground transition-opacity",
          "opacity-0 group-hover/msg:opacity-100 group-focus-within/msg:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100",
          (copied || failed) && "opacity-100",
          "hover:bg-accent/60 hover:text-foreground",
          failed && "text-destructive hover:text-destructive",
          "focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none",
        )}
      >
        {copied ? (
          <Check className="size-3" aria-hidden />
        ) : failed ? (
          <X className="size-3" aria-hidden />
        ) : (
          <Copy className="size-3" aria-hidden />
        )}
        <span aria-hidden>{copied ? "Copied" : failed ? "Copy failed" : "Copy"}</span>
      </button>
      <span role="status" aria-live="polite" className="sr-only">
        {copied ? "Copied to clipboard" : failed ? "Copy failed" : ""}
      </span>
    </div>
  );
}
