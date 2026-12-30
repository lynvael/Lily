import { CircleAlert, Clock, Coins, Hash } from "lucide-react";
import type { OverallUsage, ProfileUsage, TokenStats } from "../../../shared/api/backend";
import { StackedShareBar } from "./StatsCharts";
import { Footnote, LegendRow, SectionCard } from "./StatsCommon";
import {
  cacheHitRatio,
  formatCostSummary,
  formatDurationMs,
  formatModelRef,
  formatPercentPrecise,
  formatTokens,
  formatUnpricedNote,
  formatUsd,
  profileKey,
  splitTokenBuckets,
  timeSplitRows,
} from "../statsFormat";
import { kindTone, timeRowTone, type Tone } from "./statsTheme";

export function TokenComposition({ tokens, known }: { tokens: TokenStats; known: boolean }) {
  if (!known) {
    return (
      <p className="text-xs text-muted-foreground">Token usage not reported by the provider.</p>
    );
  }
  const buckets = splitTokenBuckets(tokens);
  const parts: { key: string; label: string; value: number; tone: Tone }[] = [
    { key: "uncached", label: "Uncached input", value: buckets.uncachedInput, tone: 4 },
    { key: "cached", label: "Cached input", value: buckets.cachedInput, tone: 2 },
    { key: "write", label: "Cache write", value: buckets.cacheWrite, tone: 3 },
    { key: "output", label: "Output", value: buckets.output, tone: 1 },
  ];
  const visible = parts.filter((part) => part.value > 0);

  if (buckets.total <= 0) {
    return <p className="text-xs text-muted-foreground">No token usage recorded.</p>;
  }

  const summary = visible
    .map(
      (part) =>
        `${part.label} ${formatTokens(part.value)} (${formatPercentPrecise(part.value / buckets.total, 1)})`,
    )
    .join(", ");

  return (
    <div className="flex min-w-0 flex-col gap-2">
      <StackedShareBar
        title="Token composition"
        ariaLabel={`Token composition: ${summary}`}
        valueFormatter={formatTokens}
        segments={visible.map((part) => ({
          label: part.label,
          value: part.value,
          tone: part.tone,
        }))}
      />
      <div className="flex min-w-0 flex-col gap-1.5">
        {visible.map((part) => (
          <div key={part.key} className="flex min-w-0 flex-col gap-1">
            <LegendRow
              tone={part.tone}
              label={part.label}
              share={formatPercentPrecise(part.value / buckets.total, 1)}
              value={formatTokens(part.value)}
            />
            {part.key === "output" && tokens.reasoning > 0 && (
              <LegendRow
                muted
                label="of which reasoning"
                value={formatTokens(tokens.reasoning)}
              />
            )}
          </div>
        ))}
      </div>
    </div>
  );
}

export function TokensCard({ overall }: { overall: OverallUsage }) {
  if (overall.llmCalls <= 0) {
    return null;
  }
  const hit = overall.llmTokensKnown ? cacheHitRatio(overall.llmTokens) : null;
  return (
    <SectionCard
      title="Tokens (LLM)"
      icon={Hash}
      action={
        hit != null ? (
          <span className="text-[11px] tabular-nums text-muted-foreground">
            Cache hit {formatPercentPrecise(hit, 2)}
          </span>
        ) : undefined
      }
      footer={
        overall.llmTokensKnown && overall.llmTokens.reasoning > 0 ? (
          <Footnote>Reasoning tokens are included in output.</Footnote>
        ) : undefined
      }
    >
      <TokenComposition tokens={overall.llmTokens} known={overall.llmTokensKnown} />
    </SectionCard>
  );
}

interface CostRow {
  key: string;
  label: string;
  micros: number;
  tone: Tone;
}

export function CostCard({
  overall,
  profiles,
}: {
  overall: OverallUsage;
  profiles: ProfileUsage[];
}) {
  if (overall.cost.pricedCalls <= 0 && overall.cost.costMicros == null) {
    return null;
  }

  const rows: CostRow[] = profiles
    .filter(
      (profile) =>
        typeof profile.cost.costMicros === "number" && Number.isFinite(profile.cost.costMicros),
    )
    .map((profile) => ({
      key: profileKey(profile),
      label: formatModelRef(profile.kind, profile.profileId, profile.model),
      micros: profile.cost.costMicros ?? 0,
      tone: kindTone(profile.kind),
    }))
    .sort((left, right) => right.micros - left.micros);

  if (
    rows.length === 0 &&
    overall.cost.costMicros != null &&
    overall.cost.costMicros > 0
  ) {
    rows.push({
      key: "all",
      label: "All priced calls",
      micros: overall.cost.costMicros,
      tone: 1,
    });
  }

  const total = rows.reduce((sum, row) => sum + row.micros, 0);
  const unpricedNote = formatUnpricedNote(overall.cost.unpricedCalls);
  const shareText = (micros: number) =>
    total > 0 ? formatPercentPrecise(micros / total, 1) : "—";
  const barLabel =
    total > 0
      ? `Cost by profile: ${rows
          .map((row) => `${row.label} ${formatUsd(row.micros)} (${shareText(row.micros)})`)
          .join(", ")}`
      : "Cost by profile";

  return (
    <SectionCard
      title="Estimated cost"
      icon={Coins}
      action={
        <span className="text-xs font-semibold tabular-nums text-foreground">
          {formatCostSummary(overall.cost)}
        </span>
      }
      footer={
        <>
          {unpricedNote !== "" && <Footnote>{unpricedNote}</Footnote>}
          <Footnote>
            Estimated from prices in Engine profiles (USD). Subscriptions and local endpoints may
            not bill per token.
          </Footnote>
        </>
      }
    >
      {rows.length > 0 && (
        <div className="flex min-w-0 flex-col gap-2">
          {total > 0 && (
            <StackedShareBar
              title="Estimated cost"
              ariaLabel={barLabel}
              valueFormatter={formatUsd}
              segments={rows.map((row) => ({
                label: row.label,
                value: row.micros,
                tone: row.tone,
              }))}
            />
          )}
          <ul className="flex min-w-0 flex-col gap-1.5">
            {rows.map((row) => (
              <li key={row.key} className="min-w-0">
                <LegendRow
                  tone={row.tone}
                  label={row.label}
                  title={row.label}
                  share={shareText(row.micros)}
                  value={formatUsd(row.micros)}
                />
              </li>
            ))}
          </ul>
        </div>
      )}
    </SectionCard>
  );
}

export function TimeCard({ overall }: { overall: OverallUsage }) {
  const rows = timeSplitRows(overall).filter((row) => row.ms > 0);
  if (rows.length === 0) {
    return null;
  }
  const total = rows.reduce((sum, row) => sum + row.ms, 0);
  const barLabel = `Time split: ${rows
    .map((row) => `${row.label} ${formatDurationMs(row.ms)} (${formatPercentPrecise(row.ms / total, 1)})`)
    .join(", ")}`;

  return (
    <SectionCard title="Time split" icon={Clock}>
      <div className="flex min-w-0 flex-col gap-2">
        <StackedShareBar
          title="Time split"
          ariaLabel={barLabel}
          valueFormatter={formatDurationMs}
          segments={rows.map((row) => ({
            label: row.label,
            value: row.ms,
            tone: timeRowTone(row.key),
          }))}
        />
        <div className="flex min-w-0 flex-col gap-1.5">
          {rows.map((row) => (
            <LegendRow
              key={row.key}
              tone={timeRowTone(row.key)}
              label={row.label}
              share={formatPercentPrecise(row.ms / total, 1)}
              value={formatDurationMs(row.ms)}
            />
          ))}
        </div>
      </div>
    </SectionCard>
  );
}

export function OutcomesCard({ overall }: { overall: OverallUsage }) {
  const failed = overall.failedCalls;
  const cancelled = overall.cancelledCalls;
  if (failed <= 0 && cancelled <= 0) {
    return null;
  }
  const total = failed + cancelled;
  const segments = [
    { key: "failed", label: "Failed calls", value: failed, tone: "danger" as Tone },
    { key: "cancelled", label: "Cancelled calls", value: cancelled, tone: 6 as Tone },
  ].filter((segment) => segment.value > 0);
  const barLabel = segments
    .map((segment) => `${segment.label} ${segment.value} (${formatPercentPrecise(segment.value / total)})`)
    .join(", ");

  return (
    <SectionCard title="Outcomes" icon={CircleAlert}>
      <div className="flex min-w-0 flex-col gap-2">
        <StackedShareBar
          title="Call outcomes"
          ariaLabel={`Call outcomes: ${barLabel}`}
          valueFormatter={(value) => String(value)}
          segments={segments.map((segment) => ({
            label: segment.label,
            value: segment.value,
            tone: segment.tone,
          }))}
        />
        <div className="flex min-w-0 flex-col gap-1.5">
          {segments.map((segment) => (
            <LegendRow
              key={segment.key}
              tone={segment.tone}
              label={segment.label}
              share={formatPercentPrecise(segment.value / total)}
              value={String(segment.value)}
            />
          ))}
        </div>
      </div>
    </SectionCard>
  );
}
