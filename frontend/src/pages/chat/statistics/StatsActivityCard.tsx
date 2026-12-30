import { useState } from "react";
import type { ReactElement } from "react";
import { Activity } from "lucide-react";
import { Bar, BarChart, Cell, XAxis, YAxis, type BarShapeProps } from "recharts";
import { cn } from "cn";
import type { ProfileUsage } from "../../../shared/api/backend";
import { ChartContainer, ChartTooltip, type ChartConfig } from "../../../shared/ui/chart";
import { Footnote, SectionCard } from "./StatsCommon";
import { ContextSparkline, type SparkPoint } from "./StatsCharts";
import {
  UNKNOWN,
  formatCost,
  formatDurationMs,
  formatKindLabel,
  formatProfileModel,
  formatSpeed,
  formatTokens,
} from "../statsFormat";
import type { ReplySeriesPoint } from "./statsSeries";
import { TONE_BG, TONE_CSS, kindTone, replyTone, type Tone } from "./statsTheme";

const MAX_REPLY_BARS = 48;

type ActivityMetric = "tokens" | "cost" | "speed";

interface ActivityDatum {
  label: string;
  value: number;
  unknown: boolean;
  fill: string;
  point: ReplySeriesPoint;
}

function replyKind(point: ReplySeriesPoint, profiles: ProfileUsage[]): string {
  const match = profiles.find(
    (profile) =>
      profile.profileId === point.profileId &&
      (profile.model === point.model || point.model === ""),
  );
  return match?.kind ?? "llm";
}

function ActivityBarShape({
  x,
  y,
  width,
  height,
  payload,
}: BarShapeProps): ReactElement | null {
  const datum = payload as ActivityDatum | undefined;
  if (!datum) {
    return null;
  }
  const px = Number(x ?? 0);
  const py = Number(y ?? 0);
  const pw = Math.max(1, Number(width ?? 0));
  const ph = Number(height ?? 0);
  if (datum.unknown) {
    const stub = 3;
    return (
      <rect
        x={px}
        y={Math.max(0, py + ph - stub)}
        width={pw}
        height={stub}
        rx={1}
        className="fill-muted-foreground/30"
      />
    );
  }
  if (ph <= 0) {
    return null;
  }
  return <rect x={px} y={py} width={pw} height={ph} rx={2} fill={datum.fill} />;
}

function ActivityTooltipContent({
  active,
  payload,
}: {
  active?: boolean;
  payload?: ReadonlyArray<{ payload?: ActivityDatum }>;
}) {
  const datum = active ? payload?.[0]?.payload : undefined;
  if (!datum) {
    return null;
  }
  const point = datum.point;
  return (
    <div className="grid min-w-[12rem] gap-1 rounded-lg border border-border/50 bg-background px-2.5 py-1.5 text-xs shadow-xl">
      <div className="flex items-center justify-between gap-2">
        <span className="font-medium text-foreground">Reply #{point.ordinal}</span>
        {point.status !== "completed" && (
          <span className="rounded bg-muted px-1 py-0.5 text-[10px] text-muted-foreground">
            {point.status}
          </span>
        )}
      </div>
      <dl className="grid grid-cols-[auto_1fr] gap-x-2 gap-y-0.5">
        <dt className="text-muted-foreground">Tokens</dt>
        <dd className="text-right tabular-nums text-foreground">
          {point.tokensTotal != null
            ? `${formatTokens(point.tokensTotal)} (${formatTokens(point.promptTokens)} in / ${formatTokens(point.completionTokens)} out)`
            : "not reported"}
        </dd>
        <dt className="text-muted-foreground">Cost</dt>
        <dd className="text-right tabular-nums text-foreground">
          {point.costMicros != null ? formatCost(point.costMicros) : "not priced"}
        </dd>
        {point.decodeTokensPerSecond != null && (
          <>
            <dt className="text-muted-foreground">Speed</dt>
            <dd className="text-right tabular-nums text-foreground">
              {formatSpeed(point.decodeTokensPerSecond)}
            </dd>
          </>
        )}
        <dt className="text-muted-foreground">Wall time</dt>
        <dd className="text-right tabular-nums text-foreground">
          {formatDurationMs(point.wallMs)}
        </dd>
      </dl>
      <p className="truncate text-[10px] text-muted-foreground">
        {formatProfileModel(point.profileId, point.model)}
      </p>
    </div>
  );
}

export function ActivityCard({
  series,
  profiles,
}: {
  series: ReplySeriesPoint[];
  profiles: ProfileUsage[];
}) {
  const [metricState, setMetricState] = useState<ActivityMetric>("tokens");
  const tokenKnown = series.some((point) => point.tokensTotal != null);
  const costKnown = series.some((point) => point.costMicros != null);
  const speedKnown = series.some((point) => point.decodeTokensPerSecond != null);

  const options: { key: ActivityMetric; label: string }[] = [
    ...(tokenKnown ? [{ key: "tokens" as const, label: "Tokens" }] : []),
    ...(costKnown ? [{ key: "cost" as const, label: "Cost" }] : []),
    ...(speedKnown ? [{ key: "speed" as const, label: "Speed" }] : []),
  ];

  if (series.length === 0 || options.length === 0) {
    return null;
  }

  const defaultMetric = options[0].key;
  const metric =
    metricState === "tokens" && tokenKnown
      ? "tokens"
      : metricState === "cost" && costKnown
        ? "cost"
        : metricState === "speed" && speedKnown
          ? "speed"
          : defaultMetric;
  const metricValue = (point: ReplySeriesPoint): number | null =>
    metric === "tokens"
      ? (point.tokensTotal ?? null)
      : metric === "cost"
        ? (point.costMicros ?? null)
        : (point.decodeTokensPerSecond ?? null);
  const formatMetric = (value: number): string =>
    metric === "tokens"
      ? formatTokens(value)
      : metric === "cost"
        ? formatCost(value)
        : formatSpeed(value);

  const visible = series.slice(-MAX_REPLY_BARS);
  const visibleKnownValues = visible
    .map(metricValue)
    .filter((value): value is number => value != null);
  const peak = visibleKnownValues.length > 0 ? Math.max(...visibleKnownValues) : null;
  const last = metricValue(visible[visible.length - 1]);
  const peakText = peak != null ? formatMetric(peak) : UNKNOWN;
  const lastText = last != null ? formatMetric(last) : UNKNOWN;
  const maxValue = Math.max(1, peak ?? 0);

  const data: ActivityDatum[] = visible.map((point) => {
    const raw = metricValue(point);
    const tone: Tone = replyTone(point, profiles);
    return {
      label: `#${point.ordinal}`,
      value: raw != null && raw > 0 ? raw : 0,
      unknown: raw == null,
      fill: TONE_CSS[tone],
      point,
    };
  });
  const hasUnknown = data.some((datum) => datum.unknown);

  const config: ChartConfig = {
    value: {
      label: metric === "tokens" ? "Tokens" : metric === "cost" ? "Cost" : "Decode speed",
      color: TONE_CSS[1],
    },
  };

  const kinds = [...new Set(visible.map((point) => replyKind(point, profiles)))];
  const latestContext = [...visible].reverse().find((point) => point.contextTokens != null);
  const contextWindow = latestContext?.contextWindow ?? 0;
  const contextSparkPoints: SparkPoint[] = visible.map((point) => ({
    label: `#${point.ordinal}`,
    value: point.contextTokens ?? null,
  }));
  const plottedContext = contextSparkPoints.filter(
    (point): point is SparkPoint & { value: number } => point.value != null,
  );
  const missingContext = visible.length - plottedContext.length;
  const firstContext = plottedContext[0];
  const latestPlottedContext = plottedContext[plottedContext.length - 1];
  const trendWord =
    firstContext && latestPlottedContext
      ? latestPlottedContext.value > firstContext.value
        ? "rising"
        : latestPlottedContext.value < firstContext.value
          ? "falling"
          : "flat"
      : "";
  const sparkAriaLabel =
    firstContext && latestPlottedContext
      ? `Context tokens across replies: first ${formatTokens(firstContext.value)} (${firstContext.label}), ${trendWord}, latest ${formatTokens(latestPlottedContext.value)} (${latestPlottedContext.label})${
          contextWindow > 0 ? ` of ${formatTokens(contextWindow)}` : ""
        }; ${plottedContext.length} of ${visible.length} shown replies plotted${
          missingContext > 0 ? `, ${missingContext} not reported` : ""
        }.`
      : "";

  const countText =
    series.length > visible.length
      ? `Last ${visible.length} of ${series.length} loaded replies with stats`
      : `${series.length} loaded ${series.length === 1 ? "reply" : "replies"} with stats`;
  const chartAriaLabel = `Per-reply ${metric} bar chart from the loaded usage messages page (not all-time), ${countText}: peak ${peakText}, last ${lastText}.${
    hasUnknown ? ` ${data.filter((datum) => datum.unknown).length} reply value(s) not reported.` : ""
  } Details are listed in the message statistics and peak/last summary.`;

  return (
    <SectionCard
      title="Activity"
      icon={Activity}
      action={
        options.length > 1 ? (
          <div
            role="group"
            aria-label="Activity metric"
            className="inline-flex rounded-md border bg-muted/40 p-0.5"
          >
            {options.map((option) => (
              <button
                key={option.key}
                type="button"
                aria-pressed={metric === option.key}
                onClick={() => setMetricState(option.key)}
                className={cn(
                  "rounded px-1.5 py-0.5 text-[10px] font-medium transition-colors",
                  "focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none",
                  metric === option.key
                    ? "bg-background text-foreground shadow-xs"
                    : "text-muted-foreground hover:text-foreground",
                )}
              >
                {option.label}
              </button>
            ))}
          </div>
        ) : undefined
      }
    >
      <div className="flex min-w-0 flex-col gap-2">
        <div className="flex min-w-0 flex-wrap items-baseline justify-between gap-x-2 gap-y-0.5 text-[11px] text-muted-foreground">
          <span>
            Loaded usage page · per-reply {metric} · {countText}
          </span>
          <span className="tabular-nums">
            Peak {peakText} · Last {lastText}
          </span>
        </div>
        <ChartContainer
          config={config}
          className="h-24 w-full aspect-auto"
          initialDimension={{ width: 300, height: 96 }}
        >
          <BarChart
            data={data}
            margin={{ top: 4, right: 0, bottom: 0, left: 0 }}
            barCategoryGap="18%"
            role="img"
            aria-label={chartAriaLabel}
            accessibilityLayer={false}
          >
            <XAxis dataKey="label" hide />
            <YAxis hide domain={[0, maxValue]} />
            <ChartTooltip
              cursor={{ fill: "var(--muted)", fillOpacity: 0.45 }}
              content={<ActivityTooltipContent />}
            />
            <Bar
              dataKey="value"
              isAnimationActive={false}
              shape={ActivityBarShape}
              activeBar={false}
              maxBarSize={28}
            >
              {data.map((datum) => (
                <Cell key={datum.point.id} fill={datum.fill} />
              ))}
            </Bar>
          </BarChart>
        </ChartContainer>
        {(kinds.length > 1 || hasUnknown) && (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[10px] text-muted-foreground">
            {kinds.length > 1 &&
              kinds.map((kind) => (
                <span key={kind} className="inline-flex items-center gap-1">
                  <span
                    className={cn("size-1.5 rounded-full", TONE_BG[kindTone(kind)])}
                    aria-hidden
                  />
                  {formatKindLabel(kind)}
                </span>
              ))}
            {hasUnknown && (
              <span className="inline-flex items-center gap-1">
                <span className="h-[3px] w-1.5 rounded-full bg-muted-foreground/30" aria-hidden />
                {metric} not reported
              </span>
            )}
          </div>
        )}
        {plottedContext.length >= 2 && latestContext && (
          <div className="flex min-w-0 flex-col gap-1 border-t border-border/60 pt-2">
            <div className="flex min-w-0 flex-wrap items-baseline justify-between gap-x-2 gap-y-0.5 text-[11px] text-muted-foreground">
              <span>
                Context across loaded replies
                {series.length > visible.length ? ` (last ${visible.length})` : ""}
              </span>
              <span className="tabular-nums">
                {formatTokens(latestContext.contextTokens)}
                {contextWindow > 0 ? ` / ${formatTokens(contextWindow)}` : ""}
              </span>
            </div>
            <ContextSparkline
              points={contextSparkPoints}
              ariaLabel={sparkAriaLabel}
            />
            {missingContext > 0 && (
              <p className="text-[10px] text-muted-foreground">
                Plotted {plottedContext.length} of {visible.length} replies with context data;
                unreported replies are gaps, not bridged.
              </p>
            )}
          </div>
        )}
      </div>
      <Footnote>
        Based on the loaded usage messages page — not all-time totals. Global all-time totals
        are shown in the summary cards above.
      </Footnote>
    </SectionCard>
  );
}
