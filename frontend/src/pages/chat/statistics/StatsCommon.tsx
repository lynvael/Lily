import { createElement, type ReactNode } from "react";
import type { LucideIcon } from "lucide-react";
import { cn } from "cn";
import { TONE_BG, TONE_TEXT, kindIcon, type Tone } from "./statsTheme";

/** Renders the shared kind icon without creating a component during render. */
export function KindGlyph({ kind, className }: { kind: string; className?: string }) {
  return createElement(kindIcon(kind), { className, "aria-hidden": true });
}

export function SectionCard({
  title,
  icon: Icon,
  action,
  footer,
  children,
  className,
}: {
  title: string;
  icon?: LucideIcon;
  action?: ReactNode;
  footer?: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  return (
    <section className={cn("flex min-w-0 flex-col gap-2 rounded-lg border bg-background/60 p-3", className)}>
      <div className="flex min-w-0 items-center justify-between gap-2">
        <h3 className="flex min-w-0 items-center gap-1.5 text-xs font-medium text-foreground">
          {Icon && <Icon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />}
          <span className="truncate">{title}</span>
        </h3>
        {action != null && <div className="shrink-0">{action}</div>}
      </div>
      {children}
      {footer != null && <div className="flex flex-col gap-1">{footer}</div>}
    </section>
  );
}

export interface KpiTileProps {
  icon: LucideIcon;
  tone: Tone;
  label: string;
  value: string;
  unit?: string;
  sub?: string;
  title?: string;
}

export function KpiTile({ icon: Icon, tone, label, value, unit, sub, title }: KpiTileProps) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5 rounded-lg border bg-background/60 p-2.5" title={title}>
      <div className="flex min-w-0 items-center gap-1.5">
        <span
          className={cn(
            "inline-flex size-5 shrink-0 items-center justify-center rounded-md bg-muted/70",
            TONE_TEXT[tone],
          )}
        >
          <Icon className="size-3" aria-hidden />
        </span>
        <span className="min-w-0 truncate text-[11px] font-medium text-muted-foreground">{label}</span>
      </div>
      <div className="flex min-w-0 flex-wrap items-baseline gap-x-1">
        <span className="text-lg leading-none font-semibold break-words tabular-nums text-foreground">
          {value}
        </span>
        {unit && <span className="text-[11px] text-muted-foreground">{unit}</span>}
      </div>
      {sub && <p className="text-[10px] leading-snug break-words text-muted-foreground">{sub}</p>}
    </div>
  );
}

export function KpiGrid({ tiles }: { tiles: KpiTileProps[] }) {
  if (tiles.length === 0) {
    return null;
  }
  return (
    <div className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(140px,100%),1fr))] gap-2">
      {tiles.map((tile) => (
        <KpiTile key={tile.label} {...tile} />
      ))}
    </div>
  );
}

export function StatRow({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="flex min-w-0 items-baseline justify-between gap-3 text-xs">
      <span className="min-w-0 text-muted-foreground">{label}</span>
      <span className="shrink-0 text-right tabular-nums text-foreground">{value}</span>
    </div>
  );
}

export function LegendRow({
  tone,
  label,
  value,
  share,
  title,
  muted = false,
}: {
  tone?: Tone;
  label: string;
  value: string;
  share?: string;
  title?: string;
  muted?: boolean;
}) {
  return (
    <div className={cn("flex min-w-0 items-center gap-2 text-xs", muted && "pl-5")}>
      {tone && <span className={cn("size-2 shrink-0 rounded-full", TONE_BG[tone])} aria-hidden />}
      <span className="min-w-0 flex-1 truncate text-muted-foreground" title={title ?? label}>
        {label}
      </span>
      {share && <span className="shrink-0 text-[11px] tabular-nums text-muted-foreground">{share}</span>}
      <span className="shrink-0 text-right tabular-nums text-foreground">{value}</span>
    </div>
  );
}

export function Footnote({ children }: { children: ReactNode }) {
  return <p className="text-[11px] leading-snug text-muted-foreground">{children}</p>;
}
