import { useId, useState, type ReactNode } from "react";
import { ChevronDown } from "lucide-react";
import { cn } from "cn";
import type { MessageStats as MessageStatsData } from "../../shared/api/backend";
import {
  contextRatio,
  formatCost,
  formatCostBreakdown,
  formatDurationMs,
  formatMessageMeta,
  formatPercent,
  formatProfileModel,
  formatSpeed,
  formatTokens,
  modelStepCount,
} from "./statsFormat";

type DetailHeadingLevel = "h3" | "h4" | "h5" | "h6";

function Section({
  title,
  children,
  footer,
  headingLevel = "h3",
}: {
  title: string;
  children: ReactNode;
  footer?: ReactNode;
  headingLevel?: DetailHeadingLevel;
}) {
  const Heading = headingLevel;
  return (
    <section className="flex flex-col gap-1">
      <Heading className="text-[11px] font-medium tracking-wide text-muted-foreground uppercase">
        {title}
      </Heading>
      <dl className="grid grid-cols-[minmax(0,1fr)_auto] items-baseline gap-x-4 gap-y-0.5">
        {children}
      </dl>
      {footer}
    </section>
  );
}

function Row({
  label,
  value,
  indent = false,
}: {
  label: string;
  value: string;
  indent?: boolean;
}) {
  return (
    <>
      <dt className={cn("text-muted-foreground", indent && "pl-3")}>{label}</dt>
      <dd className="text-right tabular-nums text-foreground">{value}</dd>
    </>
  );
}

function toolValue(tool: { count: number; failed: number; totalMs: number }): string {
  const calls = `${tool.count} ${tool.count === 1 ? "call" : "calls"}`;
  const failed = tool.failed > 0 ? ` · ${tool.failed} failed` : "";
  return `${calls} · ${formatDurationMs(tool.totalMs)}${failed}`;
}

export function MessageStatsDetail({
  stats,
  className,
  sectionHeadingLevel = "h3",
  framed = true,
}: {
  stats: MessageStatsData;
  className?: string;
  sectionHeadingLevel?: DetailHeadingLevel;
  framed?: boolean;
}) {
  const tokens = stats.tokens;
  const tokensKnown = tokens != null;
  const cachedShown = tokens != null && tokens.cachedPrompt > 0;
  const cacheWriteShown = tokens != null && tokens.cacheWrite > 0;
  const reasoningShown = tokens != null && tokens.reasoning > 0;
  const cachedValue =
    tokens && tokens.cachedPrompt > 0
      ? tokens.prompt > 0
        ? `${formatTokens(tokens.cachedPrompt)} (${formatPercent(tokens.cachedPrompt / tokens.prompt)})`
        : formatTokens(tokens.cachedPrompt)
      : "";
  const cacheWriteValue =
    tokens && tokens.cacheWrite > 0 ? formatTokens(tokens.cacheWrite) : "";
  const reasoningValue =
    tokens && tokens.reasoning > 0 ? formatTokens(tokens.reasoning) : "";
  const inputValue = tokens ? formatTokens(tokens.prompt) : "—";
  const outputValue = tokens ? formatTokens(tokens.completion) : "—";
  const totalValue = tokens ? formatTokens(tokens.total) : "—";

  const decodeTimeKnown = tokensKnown && stats.decodeMs > 0;
  const otherMs = Math.max(0, stats.wallMs - stats.modelMs - stats.toolMs);

  const contextWindow = stats.contextWindow;
  const contextKnown = stats.contextTokens != null;
  const ratio = contextRatio(stats.contextTokens, contextWindow);
  const contextPercent = ratio != null ? Math.min(1, ratio) : null;

  const attribution = formatProfileModel(stats.profileId, stats.model);
  const modelSteps = modelStepCount(stats);
  const breakdownText = stats.costBreakdown ? formatCostBreakdown(stats.costBreakdown) : "";

  return (
    <div
      className={cn(
        "w-full text-xs",
        framed && "rounded-lg border bg-background/60 p-2.5",
        className,
      )}
    >
      <div className="flex flex-col gap-2.5">
        <Section
          title="Tokens"
          headingLevel={sectionHeadingLevel}
          footer={
            !tokensKnown ? (
              <p className="text-muted-foreground">
                Token usage not reported by the provider.
              </p>
            ) : undefined
          }
        >
          <Row label="Input" value={inputValue} />
          {cachedShown && <Row label="of which cached" value={cachedValue} indent />}
          {cacheWriteShown && (
            <Row label="Cache write" value={cacheWriteValue} indent />
          )}
          <Row label="Output" value={outputValue} />
          {reasoningShown && (
            <Row label="of which reasoning" value={reasoningValue} indent />
          )}
          <Row label="Total" value={totalValue} />
        </Section>

        <Section
          title="Cost"
          headingLevel={sectionHeadingLevel}
          footer={
            breakdownText !== "" ? (
              <p className="text-muted-foreground">{breakdownText}</p>
            ) : undefined
          }
        >
          <Row
            label="Estimated cost (USD)"
            value={stats.costMicros != null ? formatCost(stats.costMicros) : "Not priced"}
          />
        </Section>

        <Section title="Speed" headingLevel={sectionHeadingLevel}>
          <Row label="Time to first token" value={formatDurationMs(stats.ttftMs)} />
          <Row label="Decode speed" value={formatSpeed(stats.decodeTokensPerSecond)} />
          <Row
            label="Decode time"
            value={decodeTimeKnown ? formatDurationMs(stats.decodeMs) : "—"}
          />
          <Row label="Model calls" value={String(modelSteps)} />
        </Section>

        <Section title="Time" headingLevel={sectionHeadingLevel}>
          <Row label="Model" value={formatDurationMs(stats.modelMs)} />
          <Row label="Tools" value={formatDurationMs(stats.toolMs)} />
          <Row label="Other" value={formatDurationMs(otherMs)} />
          <Row label="Total (wall)" value={formatDurationMs(stats.wallMs)} />
        </Section>

        {stats.toolCalls.length > 0 && (
          <Section title="Tools" headingLevel={sectionHeadingLevel}>
            {stats.toolCalls.map((tool, index) => (
              <Row
                key={`${tool.name}-${index}`}
                label={tool.name || "tool"}
                value={toolValue(tool)}
              />
            ))}
          </Section>
        )}

        <Section
          title="Context"
          headingLevel={sectionHeadingLevel}
          footer={
            contextWindow > 0 && contextPercent != null && ratio != null ? (
              <div
                className="mt-0.5 h-1 w-full overflow-hidden rounded-full bg-muted"
                aria-hidden
              >
                <div
                  className="h-full rounded-full bg-muted-foreground/50"
                  style={{ width: `${Math.round(contextPercent * 100)}%` }}
                />
              </div>
            ) : undefined
          }
        >
          {contextWindow > 0 ? (
            contextKnown && ratio != null ? (
              <Row
                label="Occupancy"
                value={`${formatTokens(stats.contextTokens)} / ${formatTokens(contextWindow)} tokens (${formatPercent(ratio)})`}
              />
            ) : (
              <Row label="Occupancy" value="—" />
            )
          ) : (
            <Row label="Occupancy" value="Window not set" />
          )}
        </Section>

        {attribution !== "" && (
          <Section title="Model" headingLevel={sectionHeadingLevel}>
            <Row label="Model" value={attribution} />
          </Section>
        )}
      </div>
    </div>
  );
}

export function MessageStats({ stats }: { stats: MessageStatsData }) {
  const [expanded, setExpanded] = useState(false);
  const detailId = useId();
  const summary = formatMessageMeta(stats);

  return (
    <div className="flex w-full max-w-md flex-col items-start px-1">
      <button
        type="button"
        aria-expanded={expanded}
        aria-controls={expanded ? detailId : undefined}
        onClick={() => setExpanded((value) => !value)}
        className={cn(
          "inline-flex max-w-full items-center gap-1 rounded px-1 py-0.5 text-left text-xs text-muted-foreground transition-opacity",
          "opacity-0 group-hover/msg:opacity-100 group-focus-within/msg:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100",
          expanded && "opacity-100",
          "hover:bg-accent/60 hover:text-foreground",
          "focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none",
        )}
      >
        <span className="min-w-0">{summary}</span>
        <ChevronDown
          className={cn("size-3 shrink-0 transition-transform", expanded && "rotate-180")}
          aria-hidden
        />
      </button>

      {expanded && (
        <div id={detailId} className="mt-1 w-full">
          <MessageStatsDetail stats={stats} />
        </div>
      )}
    </div>
  );
}
