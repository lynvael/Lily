import { X } from "lucide-react";
import { Button } from "../../components/ui/button";
import { cn } from "cn";
import {
  detailHeaderMessage,
  detailHeaderTime,
  detailTextForLine,
  formatLevelLabel,
  JOURNAL_LEVEL_CHIP_CLASSES,
} from "./journalFormat";
import type { ParsedJournalLine } from "./journalParse";

interface JournalDetailProps {
  line: ParsedJournalLine;
  onCopyRecord: () => void;
  onCopyRawLine: () => void;
  onClose: () => void;
}

export function JournalDetail({
  line,
  onCopyRecord,
  onCopyRawLine,
  onClose,
}: JournalDetailProps) {
  const level = line.kind === "record" ? line.level : null;
  const detailText = detailTextForLine(line);
  return (
    <section
      role="region"
      aria-label="Selected record"
      className="flex max-h-[45%] shrink-0 flex-col border-t bg-card/40"
    >
      <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2">
        <span className="shrink-0 font-mono text-xs tabular-nums text-muted-foreground">
          {detailHeaderTime(line)}
        </span>
        <span
          className={cn(
            "inline-flex h-5 shrink-0 items-center justify-center rounded-sm border px-1.5 text-[11px] tracking-wide",
            JOURNAL_LEVEL_CHIP_CLASSES[level ?? "raw"],
          )}
        >
          {level ? formatLevelLabel(level) : "—"}
        </span>
        <span
          className="min-w-0 flex-1 truncate text-sm font-medium"
          title={detailHeaderMessage(line)}
        >
          {detailHeaderMessage(line)}
        </span>
        <div className="flex shrink-0 flex-wrap items-center gap-1.5">
          <Button type="button" variant="outline" size="sm" onClick={onCopyRecord}>
            Copy record
          </Button>
          <Button type="button" variant="outline" size="sm" onClick={onCopyRawLine}>
            Copy raw line
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={onClose}
            aria-label="Close record"
          >
            <X className="size-3.5" aria-hidden />
            Close record
          </Button>
        </div>
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-3">
        <pre className="whitespace-pre-wrap break-all font-mono text-xs text-foreground">
          {detailText}
        </pre>
      </div>
    </section>
  );
}
