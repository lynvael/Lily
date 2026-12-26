import { useMemo } from "react";
import { Coins, Cpu, Gauge, Hash, Timer, Zap } from "lucide-react";
import { useShallow } from "zustand/react/shallow";
import type {
  ContextOccupancy,
  DialogueMessages,
  DialogueUsage,
  OverallUsage,
} from "../../lib/backend";
import { useChatStore } from "../../stores/chatStore";
import { ContextRing, StackedShareBar } from "./StatsCharts";
import { KpiGrid, type KpiTileProps } from "./StatsCommon";
import { CostCard, OutcomesCard, TimeCard, TokensCard } from "./StatsBreakdownCards";
import { ActivityCard } from "./StatsActivityCard";
import { DecisionCard, ProfilesCard, ToolsCard, VoiceCards } from "./StatsListCards";
import { StatsMessagesBlock } from "./StatsMessagesBlock";
import {
  UNKNOWN,
  cacheHitRatio,
  contextRatio,
  formatCost,
  formatDurationMs,
  formatPercent,
  formatPercentPrecise,
  formatTokens,
  formatUnpricedNote,
} from "./statsFormat";
import { aggregateToolUsage, replySeries, type ReplySeriesPoint } from "./statsSeries";

function resolveContext(
  context: ContextOccupancy | null,
  series: ReplySeriesPoint[],
): ContextOccupancy | null {
  if (context && Number.isFinite(context.usedTokens) && context.usedTokens >= 0) {
    return context;
  }
  for (let index = series.length - 1; index >= 0; index -= 1) {
    const point = series[index];
    if (point.contextTokens != null) {
      return { usedTokens: point.contextTokens, windowTokens: point.contextWindow };
    }
  }
  return null;
}

function ContextHero({
  overall,
  context,
  series,
}: {
  overall: OverallUsage;
  context: ContextOccupancy | null;
  series: ReplySeriesPoint[];
}) {
  const occupancy = resolveContext(context, series);
  if (!occupancy) {
    return null;
  }
  const used = Math.max(0, occupancy.usedTokens);
  const hasWindow = Number.isFinite(occupancy.windowTokens) && occupancy.windowTokens > 0;
  const ratio = hasWindow ? contextRatio(used, occupancy.windowTokens) : null;
  const high = ratio != null && ratio >= 0.9;
  const cacheHit = overall.llmTokensKnown ? cacheHitRatio(overall.llmTokens) : null;
  const ringLabel = hasWindow
    ? `Context window ${formatPercent(ratio)} used: ${formatTokens(used)} of ${formatTokens(occupancy.windowTokens)} tokens`
    : `Context: ${formatTokens(used)} tokens, window not set`;
  const occupancyLabel = hasWindow
    ? `Context occupancy: ${formatPercent(ratio)} (${formatTokens(used)} of ${formatTokens(occupancy.windowTokens)} tokens)`
    : "Context occupancy: window not set";

  return (
    <section
      aria-label="Context occupancy"
      className="flex min-w-0 flex-col gap-2.5 rounded-lg border bg-background/60 p-3"
    >
      <div className="flex min-w-0 items-center gap-3">
        <ContextRing
          percent={hasWindow && ratio != null ? ratio * 100 : null}
          tone={high ? "danger" : 1}
          centerLabel={hasWindow ? formatPercent(ratio) : UNKNOWN}
          ariaLabel={ringLabel}
        />
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-2 gap-y-0.5">
            <span className="text-[11px] font-medium tracking-wide text-muted-foreground uppercase">
              Context
            </span>
            {cacheHit != null && (
              <span
                className="inline-flex items-center gap-1 text-[11px] tabular-nums text-muted-foreground"
                title="Share of LLM prompt tokens served from cache"
              >
                <Zap className="size-3 text-chart-3" aria-hidden />
                Cache hit {formatPercentPrecise(cacheHit, 2)}
              </span>
            )}
          </div>
          <div className="flex min-w-0 flex-wrap items-baseline gap-x-1.5 gap-y-0.5">
            <span className="text-base leading-none font-semibold tabular-nums text-foreground">
              {formatTokens(used)}
            </span>
            {hasWindow ? (
              <>
                <span className="text-sm text-muted-foreground">/</span>
                <span className="text-sm tabular-nums text-muted-foreground">
                  {formatTokens(occupancy.windowTokens)}
                </span>
                <span className="text-[11px] text-muted-foreground">
                  · {formatPercent(ratio)} used
                </span>
              </>
            ) : (
              <span className="text-[11px] text-muted-foreground">tokens · Window not set</span>
            )}
          </div>
          <p className="text-[11px] text-muted-foreground">
            {hasWindow ? "Last reply context occupancy" : "Tokens used in the last reply"}
          </p>
        </div>
      </div>
      {hasWindow && (
        <StackedShareBar
          title="Context window"
          ariaLabel={occupancyLabel}
          valueFormatter={formatTokens}
          segments={[
            {
              label: "Used",
              value: Math.min(used, occupancy.windowTokens),
              tone: high ? "danger" : 1,
              ...(used > occupancy.windowTokens
                ? { displayValue: formatTokens(used) }
                : {}),
            },
            { label: "Free", value: Math.max(0, occupancy.windowTokens - used), tone: "neutral" },
          ]}
        />
      )}
    </section>
  );
}

function buildKpis(overall: OverallUsage): KpiTileProps[] {
  const tiles: KpiTileProps[] = [];
  const showCost =
    overall.cost.costMicros != null ||
    overall.cost.pricedCalls > 0 ||
    overall.cost.unpricedCalls > 0;
  if (showCost) {
    const unpriced = formatUnpricedNote(overall.cost.unpricedCalls);
    tiles.push({
      icon: Coins,
      tone: 3,
      label: "Estimated cost",
      value: overall.cost.costMicros != null ? formatCost(overall.cost.costMicros) : "Not priced",
      sub: unpriced !== "" ? unpriced : "from engine profile prices",
    });
  }
  if (overall.llmCalls > 0) {
    const known = overall.llmTokensKnown;
    tiles.push({
      icon: Hash,
      tone: 1,
      label: "LLM tokens",
      value: known ? formatTokens(overall.llmTokens.total) : UNKNOWN,
      sub: known
        ? `in ${formatTokens(overall.llmTokens.prompt)} · out ${formatTokens(overall.llmTokens.completion)}`
        : "not reported by provider",
    });
    if (overall.decodeTokensPerSecond != null) {
      tiles.push({
        icon: Gauge,
        tone: 2,
        label: "Decode speed",
        value: overall.decodeTokensPerSecond.toFixed(1),
        unit: "tok/s",
        sub: "average output speed",
      });
    }
    if (overall.avgTtftMs != null) {
      tiles.push({
        icon: Timer,
        tone: 4,
        label: "Avg TTFT",
        value: formatDurationMs(overall.avgTtftMs),
        sub: "time to first token",
      });
    }
    tiles.push({
      icon: Cpu,
      tone: 6,
      label: "LLM calls",
      value: String(overall.llmCalls),
      sub: `${formatDurationMs(overall.llmMs)} model time`,
    });
  }
  return tiles;
}

export function OverallView({
  usage,
  context,
  selectedProfileKey,
  onSelectProfile,
  messages,
  messagesLoading,
  messagesError,
  onMessagesRetry,
}: {
  usage: DialogueUsage;
  context: ContextOccupancy | null;
  selectedProfileKey: string;
  onSelectProfile: (key: string) => void;
  messages: DialogueMessages | null;
  messagesLoading: boolean;
  messagesError: string | null;
  onMessagesRetry: () => void;
}) {
  const { overall, profiles } = usage;
  // Only stats-bearing assistant messages matter; useShallow keeps the
  // snapshot stable while streaming deltas update a stats-less message.
  const statsMessages = useChatStore(
    useShallow((state) =>
      state.messages.filter((message) => message.role === "assistant" && message.stats != null),
    ),
  );
  // Assistant ids (stats-less included) give the true reply index; ids stay
  // stable across streaming deltas.
  const assistantIds = useChatStore(
    useShallow((state) =>
      state.messages.filter((message) => message.role === "assistant").map((message) => message.id),
    ),
  );
  const ordinals = useMemo(() => {
    const map = new Map<string, number>();
    assistantIds.forEach((id, index) => {
      map.set(id, index + 1);
    });
    return map;
  }, [assistantIds]);
  const series = useMemo(() => replySeries(statsMessages, ordinals), [statsMessages, ordinals]);
  const toolRows = useMemo(() => aggregateToolUsage(statsMessages), [statsMessages]);
  const kpis = buildKpis(overall);

  return (
    <div className="flex min-w-0 flex-col gap-3">
      <ContextHero overall={overall} context={context} series={series} />
      <KpiGrid tiles={kpis} />
      <CostCard overall={overall} profiles={profiles} />
      <TokensCard overall={overall} />
      <TimeCard overall={overall} />
      <OutcomesCard overall={overall} />
      <ActivityCard series={series} profiles={profiles} />
      <ProfilesCard
        profiles={profiles}
        overall={overall}
        models={overall.models}
        selectedKey={selectedProfileKey}
        onSelect={onSelectProfile}
      />
      <ToolsCard overall={overall} rows={toolRows} />
      <VoiceCards overall={overall} />
      <DecisionCard overall={overall} />
      <StatsMessagesBlock
        key="overall"
        messages={messages}
        loading={messagesLoading}
        error={messagesError}
        onRetry={onMessagesRetry}
      />
    </div>
  );
}
