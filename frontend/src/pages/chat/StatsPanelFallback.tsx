import { Loader2 } from "lucide-react";
import { cn } from "cn";
import type { StatsPanelLayout } from "./useStatsPanelLayout";

/** Panel-shaped placeholder while the lazy Statistics chunk loads. */
export function StatsPanelFallback({
  layout,
  overlayTop = 0,
}: {
  layout: StatsPanelLayout;
  overlayTop?: number;
}) {
  const overlay = layout.mode === "overlay";

  return (
    <aside
      id="stats-panel"
      aria-label="Dialogue statistics"
      style={{ width: layout.width, ...(overlay ? { top: overlayTop } : {}) }}
      className={cn(
        "flex min-w-0 flex-col items-center justify-center border-l",
        overlay
          ? "absolute right-0 bottom-0 z-30 min-h-0 bg-card shadow-xl"
          : "relative h-full shrink-0 bg-card/40",
      )}
    >
      <Loader2 className="size-4 animate-spin text-muted-foreground" aria-hidden />
      <span className="sr-only">Loading statistics…</span>
    </aside>
  );
}
