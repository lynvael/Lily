import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  PolarAngleAxis,
  RadialBar,
  RadialBarChart,
  XAxis,
  YAxis,
} from "recharts";
import { cn } from "cn";
import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from "../../components/ui/chart";
import { formatTokens } from "./statsFormat";
import { TONE_BG, TONE_CSS, type Tone } from "./statsTheme";

/** Thin single-value share bar; a span so it is valid inside buttons. */
export function MiniBar({ value, tone }: { value: number; tone: Tone }) {
  const clamped = Number.isFinite(value) ? Math.max(0, Math.min(1, value)) : 0;
  return (
    <span className="block h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-muted">
      <span
        className={cn("block h-full rounded-full", TONE_BG[tone])}
        style={{ width: `${clamped * 100}%` }}
      />
    </span>
  );
}

/**
 * Compact 52px radial gauge (Recharts via shadcn ChartContainer).
 * percent === null renders the empty track (window not set / unknown).
 */
export function ContextRing({
  percent,
  tone,
  centerLabel,
  ariaLabel,
}: {
  percent: number | null;
  tone: Tone;
  centerLabel: string;
  ariaLabel: string;
}) {
  const value = percent == null || !Number.isFinite(percent) ? 0 : Math.max(0, Math.min(100, percent));
  const config: ChartConfig = {
    value: { label: "Context used", color: TONE_CSS[tone] },
  };
  const data = [{ name: "context", value }];

  return (
    <div className="relative inline-flex size-[52px] shrink-0 items-center justify-center">
      <ChartContainer
        config={config}
        className="size-[52px] aspect-square"
        initialDimension={{ width: 52, height: 52 }}
      >
        <RadialBarChart
          data={data}
          innerRadius="72%"
          outerRadius="100%"
          startAngle={90}
          endAngle={-270}
          role="img"
          aria-label={ariaLabel}
          accessibilityLayer={false}
        >
          <PolarAngleAxis type="number" domain={[0, 100]} tick={false} axisLine={false} />
          <RadialBar
            dataKey="value"
            background
            cornerRadius={4}
            fill="var(--color-value)"
            isAnimationActive={false}
          />
        </RadialBarChart>
      </ChartContainer>
      <span
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 flex items-center justify-center text-[11px] font-semibold tabular-nums text-foreground"
      >
        {centerLabel}
      </span>
    </div>
  );
}

export interface ShareSegment {
  label: string;
  value: number;
  tone: Tone;
  /** Tooltip text when the bar value is visually clamped/different (e.g. over-window used). */
  displayValue?: string;
}

/**
 * Single-row stacked horizontal share bar (Recharts via shadcn ChartContainer).
 * The SVG is role="img" with an accessible summary label; the companion rows
 * in each card carry the same values as text. Tooltips are pointer-only
 * (accessibilityLayer is off to avoid an extra focus stop).
 */
export function StackedShareBar({
  segments,
  title,
  valueFormatter,
  ariaLabel,
}: {
  segments: ShareSegment[];
  title: string;
  valueFormatter: (value: number) => string;
  ariaLabel: string;
}) {
  const visible = segments.filter((segment) => Number.isFinite(segment.value) && segment.value > 0);
  const total = visible.reduce((sum, segment) => sum + segment.value, 0);

  const entries = visible.map((segment, index) => ({
    key: `s${index}`,
    ...segment,
  }));

  const config: ChartConfig = {};
  const row: Record<string, string | number> = { name: title };
  for (const entry of entries) {
    config[entry.key] = { label: entry.label, color: TONE_CSS[entry.tone] };
    row[entry.key] = entry.value;
  }
  const data = [row];

  if (total <= 0) {
    return <div role="img" aria-label={ariaLabel} className="h-4 w-full rounded-full bg-muted" />;
  }

  return (
    <ChartContainer
      config={config}
      className="h-4 w-full aspect-auto"
      initialDimension={{ width: 300, height: 16 }}
    >
      <BarChart
        data={data}
        layout="vertical"
        margin={{ top: 0, right: 0, bottom: 0, left: 0 }}
        barCategoryGap={0}
        role="img"
        aria-label={ariaLabel}
        accessibilityLayer={false}
      >
        <XAxis type="number" hide domain={[0, total]} />
        <YAxis type="category" dataKey="name" hide />
        <ChartTooltip
          cursor={false}
          content={
            <ChartTooltipContent
              indicator="dot"
              formatter={(value, name) => {
                const entry = entries.find((candidate) => candidate.label === String(name));
                const numeric = typeof value === "number" ? value : Number(value);
                const formatted = entry?.displayValue
                  ? entry.displayValue
                  : Number.isFinite(numeric)
                    ? valueFormatter(numeric)
                    : String(value);
                return (
                  <div className="flex w-full items-center gap-2">
                    <span
                      className="size-2 shrink-0 rounded-full"
                      style={{ backgroundColor: TONE_CSS[entry?.tone ?? "neutral"] }}
                      aria-hidden="true"
                    />
                    <span className="flex-1 text-muted-foreground">
                      {entry?.label ?? String(name)}
                    </span>
                    <span className="font-medium tabular-nums text-foreground">{formatted}</span>
                  </div>
                );
              }}
            />
          }
        />
        {entries.map((entry) => (
          <Bar
            key={entry.key}
            dataKey={entry.key}
            name={entry.label}
            stackId="share"
            fill={`var(--color-${entry.key})`}
            radius={2}
            barSize={8}
            isAnimationActive={false}
          />
        ))}
      </BarChart>
    </ChartContainer>
  );
}

export interface SparkPoint {
  label: string;
  /** null = context not reported for this reply; rendered as a gap, never bridged. */
  value: number | null;
}

function SparklineTooltip({
  active,
  payload,
}: {
  active?: boolean;
  payload?: ReadonlyArray<{ payload?: SparkPoint }>;
}) {
  const point = active ? payload?.[0]?.payload : undefined;
  if (!point) {
    return null;
  }
  return (
    <div className="grid gap-0.5 rounded-lg border border-border/50 bg-background px-2.5 py-1.5 text-xs shadow-xl">
      <span className="font-medium text-foreground">
        Reply {point.label.replace("#", "")}
      </span>
      <span className="tabular-nums text-muted-foreground">
        {point.value != null ? `${formatTokens(point.value)} tokens` : "Context not reported"}
      </span>
    </div>
  );
}

/** Thin context-growth area strip (Recharts via shadcn ChartContainer). */
export function ContextSparkline({
  points,
  ariaLabel,
}: {
  points: SparkPoint[];
  ariaLabel: string;
}) {
  const config: ChartConfig = {
    value: { label: "Context tokens", color: TONE_CSS[1] },
  };

  const known = points
    .map((point) => point.value)
    .filter((value): value is number => value != null);
  if (known.length < 2) {
    return null;
  }
  const min = Math.min(...known);
  const max = Math.max(...known);
  // With gaps (connectNulls=false), isolated known points render as zero-length
  // segments; show dots whenever the series is not fully contiguous.
  const hasGaps = points.some((point) => point.value == null);

  return (
    <div className="w-full min-w-0">
      <ChartContainer
        config={config}
        className="h-8 w-full aspect-auto"
        initialDimension={{ width: 280, height: 32 }}
      >
        <AreaChart
          data={points}
          margin={{ top: 3, right: 0, bottom: 0, left: 0 }}
          role="img"
          aria-label={ariaLabel}
          accessibilityLayer={false}
        >
          <XAxis dataKey="label" hide />
          <YAxis hide domain={[min, max > min ? max : min + 1]} />
          <ChartTooltip
            cursor={{ stroke: "var(--border)" }}
            content={<SparklineTooltip />}
          />
          <Area
            type="monotone"
            dataKey="value"
            stroke="var(--color-value)"
            fill="var(--color-value)"
            fillOpacity={0.16}
            strokeWidth={1.5}
            connectNulls={false}
            dot={hasGaps ? { r: 2, fill: "var(--color-value)", stroke: "none" } : false}
            activeDot={{ r: 2.5 }}
            isAnimationActive={false}
          />
        </AreaChart>
      </ChartContainer>
    </div>
  );
}
