import { useEffect, useRef } from "react";
import {
  ArrowLeft,
  AudioLines,
  Clock,
  Coins,
  Gauge,
  Hash,
  Timer,
  Type,
} from "lucide-react";
import { cn } from "cn";
import type { DialogueMessages, ProfileUsage } from "../../lib/backend";
import { KpiGrid, KindGlyph, SectionCard, Footnote, type KpiTileProps } from "./StatsCommon";
import { StatsMessagesBlock } from "./StatsMessagesBlock";
import { TokenComposition } from "./StatsBreakdownCards";
import {
  UNKNOWN,
  cacheHitRatio,
  formatCost,
  formatDurationMs,
  formatKindLabel,
  formatPercentPrecise,
  formatProfileModel,
  formatTokens,
  formatUnpricedNote,
  outcomeNote,
} from "./statsFormat";
import { TONE_TEXT, kindIcon, kindTone } from "./statsTheme";

function buildProfileKpis(profile: ProfileUsage): KpiTileProps[] {
  const kind = profile.kind;
  const tone = kindTone(kind);
  const isModelKind = kind === "llm" || kind === "decision";
  const tiles: KpiTileProps[] = [];
  const outcomes = outcomeNote(profile.failedCalls, profile.cancelledCalls);
  const callsLabel = kind === "stt" ? "Requests" : kind === "tts" ? "Phrases" : "Calls";

  tiles.push({
    icon: kindIcon(kind),
    tone,
    label: callsLabel,
    value: String(profile.calls),
    ...(outcomes !== "" ? { sub: outcomes } : {}),
  });

  if (isModelKind) {
    tiles.push({
      icon: Hash,
      tone: 1,
      label: "Tokens",
      value: profile.tokensKnown ? formatTokens(profile.tokens.total) : UNKNOWN,
      sub: profile.tokensKnown
        ? `in ${formatTokens(profile.tokens.prompt)} · out ${formatTokens(profile.tokens.completion)}`
        : "not reported by provider",
    });
    if (profile.decodeTokensPerSecond != null) {
      tiles.push({
        icon: Gauge,
        tone: 2,
        label: "Decode speed",
        value: profile.decodeTokensPerSecond.toFixed(1),
        unit: "tok/s",
        sub: "average output speed",
      });
    }
    if (profile.avgTtftMs != null) {
      tiles.push({
        icon: Timer,
        tone: 4,
        label: "Avg TTFT",
        value: formatDurationMs(profile.avgTtftMs),
        sub: "time to first token",
      });
    }
    tiles.push({
      icon: Clock,
      tone: 6,
      label: "Time",
      value: formatDurationMs(profile.timeMs),
    });
  } else if (kind === "stt") {
    if (profile.audioInMs > 0) {
      tiles.push({
        icon: AudioLines,
        tone: 2,
        label: "Audio input",
        value: formatDurationMs(profile.audioInMs),
      });
    }
    if (profile.timeMs > 0) {
      tiles.push({ icon: Clock, tone: 6, label: "Time", value: formatDurationMs(profile.timeMs) });
    }
  } else if (kind === "tts") {
    if (profile.charsIn > 0) {
      tiles.push({
        icon: Type,
        tone: 3,
        label: "Characters",
        value: formatTokens(profile.charsIn),
      });
    }
    if (profile.audioOutMs > 0) {
      tiles.push({
        icon: AudioLines,
        tone: 3,
        label: "Audio produced",
        value: formatDurationMs(profile.audioOutMs),
      });
    }
    if (profile.avgTtftMs != null) {
      tiles.push({
        icon: Timer,
        tone: 4,
        label: "First-audio latency",
        value: formatDurationMs(profile.avgTtftMs),
      });
    }
    if (profile.timeMs > 0) {
      tiles.push({ icon: Clock, tone: 6, label: "Time", value: formatDurationMs(profile.timeMs) });
    }
  } else if (profile.timeMs > 0) {
    tiles.push({ icon: Clock, tone: 6, label: "Time", value: formatDurationMs(profile.timeMs) });
  }

  if (
    profile.cost.costMicros != null ||
    profile.cost.pricedCalls > 0 ||
    profile.cost.unpricedCalls > 0
  ) {
    const unpriced = formatUnpricedNote(profile.cost.unpricedCalls);
    tiles.push({
      icon: Coins,
      tone: 3,
      label: "Estimated cost",
      value: profile.cost.costMicros != null ? formatCost(profile.cost.costMicros) : "Not priced",
      sub: unpriced !== "" ? unpriced : "from engine profile prices",
    });
  }

  return tiles;
}

export function ProfileView({
  profile,
  onBack,
  autoFocusBack = false,
  messages,
  messagesLoading,
  messagesError,
  onMessagesRetry,
}: {
  profile: ProfileUsage;
  onBack: () => void;
  autoFocusBack?: boolean;
  messages: DialogueMessages | null;
  messagesLoading: boolean;
  messagesError: string | null;
  onMessagesRetry: () => void;
}) {
  const kind = profile.kind;
  const tone = kindTone(kind);
  const attribution = formatProfileModel(profile.profileId, profile.model);
  const isModelKind = kind === "llm" || kind === "decision";
  const kpis = buildProfileKpis(profile);
  const hit = isModelKind && profile.tokensKnown ? cacheHitRatio(profile.tokens) : null;
  const unpricedNote = formatUnpricedNote(profile.cost.unpricedCalls);
  const showCostNote =
    profile.cost.costMicros != null ||
    profile.cost.pricedCalls > 0 ||
    profile.cost.unpricedCalls > 0;
  const backButtonRef = useRef<HTMLButtonElement>(null);

  // Only move focus here when the user selected this profile while the panel was open.
  useEffect(() => {
    if (autoFocusBack) {
      backButtonRef.current?.focus({ preventScroll: true });
    }
  }, [autoFocusBack]);

  return (
    <div className="flex min-w-0 flex-col gap-3">
      <section className="flex min-w-0 flex-col gap-2 rounded-lg border bg-background/60 p-3">
        <button
          ref={backButtonRef}
          type="button"
          onClick={onBack}
          className="-ml-1 inline-flex w-fit items-center gap-1 rounded px-1 py-0.5 text-[11px] text-muted-foreground transition-colors hover:bg-accent/60 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        >
          <ArrowLeft className="size-3" aria-hidden />
          All statistics
        </button>
        <div className="flex min-w-0 items-center gap-2.5">
          <span
            className={cn(
              "inline-flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted/70",
              TONE_TEXT[tone],
            )}
          >
            <KindGlyph kind={kind} className="size-4" />
          </span>
          <div className="flex min-w-0 flex-1 flex-col gap-0.5">
            <h3 className="text-sm font-semibold text-foreground">{formatKindLabel(kind)}</h3>
            <p className="text-xs break-words text-muted-foreground">{attribution || UNKNOWN}</p>
          </div>
        </div>
      </section>

      <KpiGrid tiles={kpis} />

      {isModelKind && (
        <SectionCard
          title="Tokens"
          icon={Hash}
          action={
            hit != null ? (
              <span className="text-[11px] tabular-nums text-muted-foreground">
                Cache hit {formatPercentPrecise(hit, 2)}
              </span>
            ) : undefined
          }
          footer={
            profile.tokensKnown && profile.tokens.reasoning > 0 ? (
              <Footnote>Reasoning tokens are included in output.</Footnote>
            ) : undefined
          }
        >
          <TokenComposition tokens={profile.tokens} known={profile.tokensKnown} />
        </SectionCard>
      )}

      {showCostNote && (
        <div className="flex flex-col gap-1">
          {unpricedNote !== "" && <Footnote>{unpricedNote}</Footnote>}
          <Footnote>
            Estimated from prices in Engine profiles (USD). Subscriptions and local endpoints may
            not bill per token.
          </Footnote>
        </div>
      )}

      <StatsMessagesBlock
        key={`${profile.kind}:${profile.profileId}:${profile.model}`}
        messages={messages}
        loading={messagesLoading}
        error={messagesError}
        onRetry={onMessagesRetry}
        profileKind={profile.kind}
        profileId={profile.profileId}
        profileModel={profile.model}
      />
    </div>
  );
}
