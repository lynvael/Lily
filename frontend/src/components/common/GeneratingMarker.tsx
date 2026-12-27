import { LoaderCircle } from "lucide-react";
import { cn } from "cn";
import { GENERATING_REPLY_LABEL } from "../../stores/backgroundGeneration";

export function GeneratingMarker({
  className,
  descriptionId,
}: {
  className?: string;
  descriptionId?: string;
}) {
  return (
    <span
      title={GENERATING_REPLY_LABEL}
      className={cn("inline-flex shrink-0 items-center text-primary", className)}
    >
      <LoaderCircle className="size-3.5" aria-hidden />
      {descriptionId === undefined ? (
        <span className="sr-only">{GENERATING_REPLY_LABEL}</span>
      ) : (
        <span id={descriptionId} hidden>
          {GENERATING_REPLY_LABEL}
        </span>
      )}
    </span>
  );
}
