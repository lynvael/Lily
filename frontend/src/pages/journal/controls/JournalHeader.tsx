import { Copy, FolderOpen } from "lucide-react";
import { ErrorNotice } from "../../../shared/ui/ErrorNotice";
import { Button } from "../../../shared/ui/button";
import { Label } from "../../../shared/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "../../../shared/ui/select";
import type { JournalInfo, JournalSource } from "../../../shared/api/backend";
import {
  formatJournalSizeLine,
  middleTruncate,
  sourceLabel,
} from "../journalFormat";

interface JournalHeaderProps {
  info: JournalInfo;
  source: JournalSource;
  filePath: string;
  fileSizeBytes: number;
  visibleCount: number;
  copyNotice: { kind: "idle" | "copied" | "error"; text: string };
  locationError: string | null;
  onSourceChange: (source: JournalSource) => void;
  onCopyVisible: () => void;
  onOpenLocation: () => void;
}

export function JournalHeader({
  info,
  source,
  filePath,
  fileSizeBytes,
  visibleCount,
  copyNotice,
  locationError,
  onSourceChange,
  onCopyVisible,
  onOpenLocation,
}: JournalHeaderProps) {
  const sizeLine = formatJournalSizeLine(fileSizeBytes, info.maxFileSizeBytes);
  const truncatedPath = filePath ? middleTruncate(filePath, 72) : "—";
  return (
    <header className="shrink-0 border-b bg-card/20 px-4 py-3">
      <div className="flex flex-wrap items-start gap-x-4 gap-y-2">
        <div className="min-w-0 flex-1 basis-[280px] space-y-1">
          <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <h1 className="text-lg font-semibold tracking-tight">Journal</h1>
            <span className="text-xs text-muted-foreground">{sizeLine}</span>
          </div>
          <p
            className="truncate font-mono text-xs text-muted-foreground"
            title={filePath || undefined}
          >
            {truncatedPath}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center gap-2">
            <Label htmlFor="journal-source" className="text-xs text-muted-foreground">
              Log file
            </Label>
            <Select
              value={source}
              onValueChange={(value) => {
                if (value === "current" || value === "previous") {
                  onSourceChange(value);
                }
              }}
            >
              <SelectTrigger id="journal-source" size="sm" className="w-[210px]">
                <SelectValue>{sourceLabel(source)}</SelectValue>
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="current">{sourceLabel("current")}</SelectItem>
                <SelectItem value="previous" disabled={!info.backupAvailable}>
                  {sourceLabel("previous")}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>

          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={onCopyVisible}
            disabled={visibleCount === 0}
            title={`Copy ${visibleCount} visible records`}
          >
            <Copy className="size-3.5" aria-hidden />
            Copy
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={onOpenLocation}
            title="Open the log file location"
          >
            <FolderOpen className="size-3.5" aria-hidden />
            Open file location
          </Button>
          {copyNotice.kind === "copied" ? (
            <span role="status" aria-live="polite" className="text-xs text-muted-foreground">
              {copyNotice.text}
            </span>
          ) : copyNotice.kind === "error" ? (
            <span role="alert" className="text-xs text-destructive">
              {copyNotice.text}
            </span>
          ) : null}
        </div>
      </div>
      {locationError !== null ? (
        <ErrorNotice
          operation="journal.location"
          diagnostic={locationError}
          onRetry={onOpenLocation}
          className="mt-2 px-3 py-2 text-xs"
        />
      ) : null}
    </header>
  );
}
