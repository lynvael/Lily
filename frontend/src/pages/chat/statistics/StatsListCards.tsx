import { Activity, GitBranch, Mic, Volume2, Wrench } from "lucide-react";
import { cn } from "cn";
import type { ModelRef, OverallUsage, ProfileUsage } from "../../../shared/api/backend";
import { MiniBar } from "./StatsCharts";
import { Footnote, KindGlyph, SectionCard, StatRow } from "./StatsCommon";
import {
  UNKNOWN,
  callsLabel,
  countWithOutcomes,
  formatCost,
  formatDurationMs,
  formatModelRef,
  formatPercentPrecise,
  formatTokens,
  formatUsd,
  outcomeNote,
  profileKey,
} from "../statsFormat";
import { TONE_BG, TONE_TEXT, kindTone } from "./statsTheme";

type ShareMode = "cost" | "tokens" | "calls";

export function ProfilesCard({
  profiles,
  overall,
  models,
  selectedKey,
  onSelect,
}: {
  profiles: ProfileUsage[];
  overall: OverallUsage;
  models: ModelRef[];
  selectedKey?: string;
  onSelect: (key: string) => void;
}) {
  if (profiles.length === 0) {
    if (models.length === 0) {
      return null;
    }
    return (
      <SectionCard title="Models" icon={Activity}>
        <ul className="flex min-w-0 flex-col gap-1.5">
          {models.map((model, index) => (
            <li
              key={`${model.kind}-${model.profileId}-${model.model}-${index}`}
              className="flex min-w-0 items-center gap-2 text-xs"
            >
              <span
                className={cn("size-2 shrink-0 rounded-full", TONE_BG[kindTone(model.kind)])}
                aria-hidden
              />
              <span className="min-w-0 truncate text-muted-foreground">
                {formatModelRef(model.kind, model.profileId, model.model)}
              </span>
            </li>
          ))}
        </ul>
      </SectionCard>
    );
  }

  const costMode =
    (overall.cost.costMicros != null || overall.cost.pricedCalls > 0) &&
    profiles.some(
      (profile) =>
        typeof profile.cost.costMicros === "number" && Number.isFinite(profile.cost.costMicros),
    );
  const tokenMode =
    !costMode &&
    profiles.every(
      (profile) =>
        (profile.kind === "llm" || profile.kind === "decision") && profile.tokensKnown,
    ) &&
    profiles.some((profile) => profile.tokens.total > 0);
  const mode: ShareMode = costMode ? "cost" : tokenMode ? "tokens" : "calls";

  const totalCost = profiles.reduce(
    (sum, profile) =>
      sum +
      (typeof profile.cost.costMicros === "number" && Number.isFinite(profile.cost.costMicros)
        ? Math.max(0, profile.cost.costMicros)
        : 0),
    0,
  );
  const totalTokens = profiles.reduce(
    (sum, profile) =>
      sum +
      ((profile.kind === "llm" || profile.kind === "decision") && profile.tokensKnown
        ? profile.tokens.total
        : 0),
    0,
  );
  const totalCalls = profiles.reduce((sum, profile) => sum + profile.calls, 0);

  return (
    <SectionCard
      title="Profiles"
      icon={Activity}
      action={
        <span className="text-[11px] text-muted-foreground">
          {mode === "cost" ? "Share by cost" : mode === "tokens" ? "Share by tokens" : "Share by calls"}
        </span>
      }
    >
      <ul className="flex min-w-0 flex-col gap-1">
        {profiles.map((profile) => {
          const key = profileKey(profile);
          const active = selectedKey === key;
          const tone = kindTone(profile.kind);
          const isTokenKind = profile.kind === "llm" || profile.kind === "decision";
          const label = formatModelRef(profile.kind, profile.profileId, profile.model);
          const sub = callsLabel(profile.calls, profile.failedCalls, profile.cancelledCalls);

          let right: string;
          let share: number | null;
          let detail: string;
          if (mode === "cost") {
            const micros =
              typeof profile.cost.costMicros === "number" &&
              Number.isFinite(profile.cost.costMicros)
                ? profile.cost.costMicros
                : null;
            if (micros != null) {
              right = formatUsd(micros);
              share = totalCost > 0 ? Math.max(0, micros) / totalCost : 0;
            } else {
              right = "Not priced";
              share = null;
            }
            const tokensPart =
              isTokenKind && profile.tokensKnown
                ? ` · ${formatTokens(profile.tokens.total)} tokens`
                : "";
            detail = `${sub}${tokensPart}`;
          } else if (mode === "tokens") {
            const tokens = isTokenKind && profile.tokensKnown ? profile.tokens.total : null;
            right = tokens != null ? formatTokens(tokens) : UNKNOWN;
            share = tokens != null && totalTokens > 0 ? Math.max(0, tokens) / totalTokens : null;
            detail = sub;
          } else {
            right = `${profile.calls} ${profile.calls === 1 ? "call" : "calls"}`;
            share = totalCalls > 0 ? Math.max(0, profile.calls) / totalCalls : null;
            const parts: string[] = [];
            const extras = outcomeNote(profile.failedCalls, profile.cancelledCalls);
            if (extras) {
              parts.push(extras);
            }
            if (isTokenKind && profile.tokensKnown) {
              parts.push(`${formatTokens(profile.tokens.total)} tokens`);
            } else if (profile.cost.costMicros != null) {
              parts.push(formatCost(profile.cost.costMicros));
            }
            detail = parts.join(" · ");
          }

          return (
            <li key={key} className="min-w-0">
              <button
                type="button"
                aria-pressed={active}
                onClick={() => onSelect(key)}
                title={`${label}${detail ? ` · ${detail}` : ""}`}
                className={cn(
                  "flex w-full min-w-0 flex-col gap-1 rounded-md border border-transparent px-2 py-1.5 text-left transition-colors",
                  "hover:bg-accent/50 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none",
                  active && "border-border bg-accent/60",
                )}
              >
                <span className="flex min-w-0 items-center gap-1.5">
                  <KindGlyph kind={profile.kind} className={cn("size-3.5 shrink-0", TONE_TEXT[tone])} />
                  <span className="min-w-0 flex-1 truncate text-xs font-medium text-foreground">
                    {label}
                  </span>
                  <span className="shrink-0 text-xs tabular-nums text-foreground">{right}</span>
                </span>
                <span className="flex min-w-0 items-center gap-2 pl-5">
                  {share != null ? (
                    <MiniBar value={share} tone={tone} />
                  ) : (
                    <span className="block h-1.5 min-w-0 flex-1 rounded-full bg-muted" aria-hidden />
                  )}
                  <span className="w-10 shrink-0 text-right text-[10px] tabular-nums text-muted-foreground">
                    {share != null ? formatPercentPrecise(share, 1) : UNKNOWN}
                  </span>
                </span>
                {detail !== "" && (
                  <span className="pl-5 text-[10px] break-words text-muted-foreground">{detail}</span>
                )}
              </button>
            </li>
          );
        })}
      </ul>
    </SectionCard>
  );
}

export function ToolsCard({
  overall,
  rows,
}: {
  overall: OverallUsage;
  rows: { name: string; count: number; failed: number; totalMs: number }[];
}) {
  if (rows.length === 0) {
    if (overall.toolCalls <= 0) {
      return null;
    }
    return (
      <SectionCard
        title="Tools"
        icon={Wrench}
        footer={<Footnote>All-time totals for the whole dialogue.</Footnote>}
      >
        <div className="flex min-w-0 flex-col gap-1">
          <StatRow label="Calls" value={String(overall.toolCalls)} />
          <StatRow label="Failed" value={String(overall.toolFailed)} />
          <StatRow label="Time" value={formatDurationMs(overall.toolMs)} />
        </div>
      </SectionCard>
    );
  }

  const totalCount = rows.reduce((sum, row) => sum + Math.max(0, row.count), 0);
  return (
    <SectionCard
      title="Tools"
      icon={Wrench}
      action={
        <span className="text-[11px] tabular-nums text-muted-foreground">
          All-time: {overall.toolCalls} {overall.toolCalls === 1 ? "call" : "calls"} · {formatDurationMs(overall.toolMs)}
        </span>
      }
      footer={
        <Footnote>
          Tool breakdown is based on the loaded usage messages page — not all-time totals.
          Shares are within loaded tool calls; all-time totals are shown above.
        </Footnote>
      }
    >
      <p className="text-[10px] text-muted-foreground">
        Loaded usage messages page breakdown
      </p>
      <ul className="flex min-w-0 flex-col gap-2">
        {rows.map((row) => {
          const share = totalCount > 0 ? Math.max(0, row.count) / totalCount : 0;
          return (
            <li key={row.name} className="flex min-w-0 flex-col gap-1">
              <div className="flex min-w-0 items-center gap-2 text-xs">
                <span className="size-2 shrink-0 rounded-full bg-chart-5" aria-hidden />
                <span className="min-w-0 flex-1 truncate text-foreground" title={row.name}>
                  {row.name}
                </span>
                <span className="shrink-0 tabular-nums text-foreground">
                  {row.count} {row.count === 1 ? "call" : "calls"}
                </span>
              </div>
              <div className="flex min-w-0 items-center gap-2 pl-4">
                <MiniBar value={share} tone={5} />
                <span className="w-10 shrink-0 text-right text-[10px] tabular-nums text-muted-foreground">
                  {formatPercentPrecise(share, 1)}
                </span>
              </div>
              <span className="pl-4 text-[10px]">
                <span className="text-muted-foreground">{formatDurationMs(row.totalMs)}</span>
                {row.failed > 0 && (
                  <span className="text-destructive"> · {row.failed} failed</span>
                )}
              </span>
            </li>
          );
        })}
      </ul>
    </SectionCard>
  );
}

export function VoiceCards({ overall }: { overall: OverallUsage }) {
  return (
    <>
      {overall.sttRequests > 0 && (
        <SectionCard title="Speech to text" icon={Mic}>
          <div className="flex min-w-0 flex-col gap-1">
            <StatRow
              label="Requests"
              value={countWithOutcomes(overall.sttRequests, overall.sttFailed)}
            />
            <StatRow label="Audio input" value={formatDurationMs(overall.audioInMs)} />
            <StatRow label="Time" value={formatDurationMs(overall.sttMs)} />
          </div>
        </SectionCard>
      )}
      {overall.ttsPhrases > 0 && (
        <SectionCard title="Text to speech" icon={Volume2}>
          <div className="flex min-w-0 flex-col gap-1">
            <StatRow
              label="Phrases"
              value={countWithOutcomes(overall.ttsPhrases, overall.ttsFailed)}
            />
            <StatRow label="Characters" value={formatTokens(overall.charsIn)} />
            <StatRow label="Audio produced" value={formatDurationMs(overall.audioOutMs)} />
            <StatRow label="First-audio latency" value={formatDurationMs(overall.ttftTtsMs)} />
          </div>
        </SectionCard>
      )}
    </>
  );
}

export function DecisionCard({ overall }: { overall: OverallUsage }) {
  if (overall.decisionCalls <= 0) {
    return null;
  }
  return (
    <SectionCard
      title="Decision model"
      icon={GitBranch}
      footer={<Footnote>Cost included in the total.</Footnote>}
    >
      <div className="flex min-w-0 flex-col gap-1">
        <StatRow label="Calls" value={String(overall.decisionCalls)} />
        <StatRow
          label="Tokens"
          value={overall.decisionTokensKnown ? formatTokens(overall.decisionTokens.total) : UNKNOWN}
        />
        <StatRow label="Time" value={formatDurationMs(overall.decisionMs)} />
      </div>
    </SectionCard>
  );
}
