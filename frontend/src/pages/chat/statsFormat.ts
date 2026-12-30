// Pure display formatting for dialogue statistics (no React, no store access).
// Rounding is display-only; storage stays integer micro-USD and integer ms.
// Unknown or missing values render as "—", never as 0.

import type {
  CostBreakdown,
  CostSummary,
  DecisionCall,
  UsageSummary,
  MessageStats,
  OverallUsage,
  ProfileUsage,
  TokenStats,
} from "../../shared/api/backend";

export const UNKNOWN = "—";

function isFiniteNumber(value: number | null | undefined): value is number {
  return typeof value === "number" && Number.isFinite(value);
}

function oneDecimal(value: number): string {
  const rounded = Math.round(value * 10) / 10;
  return Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1);
}

/** Compact token/count format: 840, 512, 1.2k, 12.4k, 1.2M. */
export function formatTokens(value: number | null | undefined): string {
  if (!isFiniteNumber(value)) {
    return UNKNOWN;
  }
  const abs = Math.abs(value);
  if (abs < 1000) {
    const rounded = Math.round(value);
    if (Math.abs(rounded) < 1000) {
      return String(rounded);
    }
  }
  const thousands = Math.round(value / 100) / 10;
  if (Math.abs(thousands) < 1000) {
    return `${oneDecimal(thousands)}k`;
  }
  const millions = Math.round(value / 100_000) / 10;
  return `${oneDecimal(millions)}M`;
}

/** Duration: 850 ms, 2.1 s, 1m 12s. */
export function formatDurationMs(ms: number | null | undefined): string {
  if (!isFiniteNumber(ms) || ms < 0) {
    return UNKNOWN;
  }
  const roundedMs = Math.round(ms);
  if (roundedMs < 1000) {
    return `${roundedMs} ms`;
  }
  const wholeSeconds = Math.round(roundedMs / 1000);
  if (wholeSeconds < 60) {
    const seconds = Math.round(roundedMs / 100) / 10;
    return `${oneDecimal(seconds)} s`;
  }
  const minutes = Math.floor(wholeSeconds / 60);
  const seconds = wholeSeconds % 60;
  return `${minutes}m ${seconds}s`;
}

/** Decode speed: 42.3 tok/s. */
export function formatSpeed(tps: number | null | undefined): string {
  if (!isFiniteNumber(tps) || tps < 0) {
    return UNKNOWN;
  }
  return `${tps.toFixed(1)} tok/s`;
}

/** Ratio [0..1] as an integer percentage: 16%. */
export function formatPercent(ratio: number | null | undefined): string {
  if (!isFiniteNumber(ratio)) {
    return UNKNOWN;
  }
  return `${Math.round(ratio * 100)}%`;
}

/** Ratio [0..1] with configurable decimals, trailing zeros trimmed: 97.46%, 12.5%. */
export function formatPercentPrecise(ratio: number | null | undefined, digits = 1): string {
  if (!isFiniteNumber(ratio)) {
    return UNKNOWN;
  }
  const factor = 10 ** digits;
  const rounded = Math.round(ratio * 100 * factor) / factor;
  const text = rounded.toFixed(digits).replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "");
  return `${text === "" || text === "-0" ? "0" : text}%`;
}

/** USD amount without the estimate prefix: $0.0042 under $1, $1.23 otherwise (half-up). */
export function formatUsd(micros: number | null | undefined): string {
  if (!isFiniteNumber(micros)) {
    return UNKNOWN;
  }
  const value = Math.max(0, Math.round(micros));
  if (value === 0) {
    return "$0.00";
  }
  if (value < 1_000_000) {
    const tenThousandths = Math.floor((value + 50) / 100);
    if (tenThousandths === 0) {
      return "<$0.0001";
    }
    if (tenThousandths < 10_000) {
      const dollars = Math.floor(tenThousandths / 10_000);
      const fraction = String(tenThousandths % 10_000).padStart(4, "0");
      return `$${dollars}.${fraction}`;
    }
  }
  const cents = Math.floor((value + 5_000) / 10_000);
  const dollars = Math.floor(cents / 100);
  const fraction = String(cents % 100).padStart(2, "0");
  return `$${dollars}.${fraction}`;
}

/** Estimated cost label: ~$0.0042. */
export function formatCost(micros: number | null | undefined): string {
  if (!isFiniteNumber(micros)) {
    return UNKNOWN;
  }
  return `~${formatUsd(micros)}`;
}

/** Cost summary primary value: "~$0.0183" or "Not priced" when nothing is priced. */
export function formatCostSummary(cost: CostSummary): string {
  return cost.costMicros == null ? "Not priced" : formatCost(cost.costMicros);
}

/** Cost split line: `Input $… · Output $… · Cached $… · Cache write $…` (present fields only). */
export function formatCostBreakdown(breakdown: CostBreakdown): string {
  const parts: string[] = [];
  if (isFiniteNumber(breakdown.inputMicros)) {
    parts.push(`Input ${formatUsd(breakdown.inputMicros)}`);
  }
  if (isFiniteNumber(breakdown.outputMicros)) {
    parts.push(`Output ${formatUsd(breakdown.outputMicros)}`);
  }
  if (isFiniteNumber(breakdown.cachedMicros)) {
    parts.push(`Cached ${formatUsd(breakdown.cachedMicros)}`);
  }
  if (isFiniteNumber(breakdown.cacheWriteMicros)) {
    parts.push(`Cache write ${formatUsd(breakdown.cacheWriteMicros)}`);
  }
  return parts.join(" · ");
}

/** Note for unpriced billable calls: "2 billable calls not priced". */
export function formatUnpricedNote(calls: number): string {
  if (!isFiniteNumber(calls) || calls <= 0) {
    return "";
  }
  return `${Math.round(calls)} billable ${calls === 1 ? "call" : "calls"} not priced`;
}

/** Selector label for a profile entry: "LLM · openai-main · gpt-4o-mini". */
export function formatKindLabel(kind: string): string {
  switch (kind) {
    case "llm":
      return "LLM";
    case "stt":
      return "STT";
    case "tts":
      return "TTS";
    case "decision":
      return "Decision";
    default:
      return kind;
  }
}

export function formatModelRef(kind: string, profileId: string, model: string): string {
  return [formatKindLabel(kind), profileId, model]
    .map((part) => part.trim())
    .filter((part) => part !== "")
    .join(" · ");
}

/** Model attribution row: "openai-main · gpt-4o-mini". */
export function formatProfileModel(profileId: string, model: string): string {
  return [profileId, model]
    .map((part) => part.trim())
    .filter((part) => part !== "")
    .join(" · ");
}

export function contextRatio(
  usedTokens: number | null | undefined,
  windowTokens: number | null | undefined,
): number | null {
  if (!isFiniteNumber(usedTokens) || !isFiniteNumber(windowTokens) || windowTokens <= 0) {
    return null;
  }
  return Math.max(0, usedTokens / windowTokens);
}

export function modelStepCount(stats: MessageStats): number {
  return (stats.steps ?? []).filter((step) => step.kind === "model").length;
}

export function toolCallCount(stats: MessageStats): number {
  return (stats.toolCalls ?? []).reduce(
    (sum, tool) => sum + (isFiniteNumber(tool.count) ? tool.count : 0),
    0,
  );
}

/**
 * Compact per-message meta line (known segments only, in the agreed order):
 * `~$0.0042 · 1.2k in · 512 out · 42.3 tok/s · 2.1 s · 1 tool`.
 */
export function formatMessageMeta(stats: MessageStats): string {
  const parts: string[] = [];
  if (stats.costMicros != null) {
    parts.push(formatCost(stats.costMicros));
  }
  if (stats.tokens) {
    parts.push(`${formatTokens(stats.tokens.prompt)} in`);
    parts.push(`${formatTokens(stats.tokens.completion)} out`);
  }
  if (stats.decodeTokensPerSecond != null) {
    parts.push(formatSpeed(stats.decodeTokensPerSecond));
  }
  parts.push(formatDurationMs(stats.wallMs));
  const tools = toolCallCount(stats);
  if (tools > 0) {
    parts.push(`${tools} ${tools === 1 ? "tool" : "tools"}`);
  }
  return parts.join(" · ");
}

/** Local message timestamp: `YYYY-MM-DD HH:mm:ss`. */
export function formatMessageDateTime(iso: string): string {
  const date = new Date(iso);
  if (iso.trim() === "") {
    return UNKNOWN;
  }
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  const pad = (value: number): string => String(value).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

/** Pretty-printed provider JSON; falls back to the raw string when it does not parse. */
export function formatPrettyJson(raw: string): string {
  try {
    return JSON.stringify(JSON.parse(raw), null, 2) ?? raw;
  } catch {
    return raw;
  }
}

/** Decision call meta line: `recordId · occurredAt · outcome · duration · tokens · cost · Effective · Fallback`. */
export function formatDecisionCallMeta(call: DecisionCall): string {
  const parts: string[] = [
    call.recordId || UNKNOWN,
    call.occurredAt ? formatMessageDateTime(call.occurredAt) : UNKNOWN,
    call.outcome || UNKNOWN,
    formatDurationMs(call.durationMs),
    call.tokensKnown ? formatTokens(call.tokens.total) : UNKNOWN,
    call.costMicros != null ? formatCost(call.costMicros) : UNKNOWN,
  ];
  const effective = call.detail?.effective ?? "";
  if (effective !== "") {
    parts.push(`Effective: ${effective}`);
  }
  const fallback = call.detail?.fallback ?? "";
  if (fallback !== "") {
    parts.push(`Fallback: ${fallback}`);
  }
  return parts.join(" · ");
}

/** True when the dialogue summary has any recorded usage at all. */
export function hasDialogueUsage(usage: UsageSummary): boolean {
  const overall = usage.overall;
  return (
    usage.profiles.length > 0 ||
    overall.models.length > 0 ||
    overall.llmCalls > 0 ||
    overall.decisionCalls > 0 ||
    overall.toolCalls > 0 ||
    overall.sttRequests > 0 ||
    overall.ttsPhrases > 0 ||
    overall.cost.pricedCalls > 0 ||
    overall.cost.unpricedCalls > 0
  );
}

/** Stable scope key for one profile entry. */
export function profileKey(profile: ProfileUsage): string {
  return JSON.stringify([profile.kind, profile.profileId, profile.model]);
}

/** "2 (1 failed, 1 cancelled)" or "2". */
export function countWithOutcomes(count: number, failed: number, cancelled = 0): string {
  const extras: string[] = [];
  if (failed > 0) {
    extras.push(`${failed} failed`);
  }
  if (cancelled > 0) {
    extras.push(`${cancelled} cancelled`);
  }
  return extras.length > 0 ? `${count} (${extras.join(", ")})` : String(count);
}

/** "1 failed, 1 cancelled" or "" when no adverse outcomes. */
export function outcomeNote(failed: number, cancelled = 0): string {
  const parts: string[] = [];
  if (failed > 0) {
    parts.push(`${failed} failed`);
  }
  if (cancelled > 0) {
    parts.push(`${cancelled} cancelled`);
  }
  return parts.join(" · ");
}

/** "3 calls · 1 failed" or "1 call". */
export function callsLabel(count: number, failed = 0, cancelled = 0): string {
  const noun = count === 1 ? "call" : "calls";
  const extras = outcomeNote(failed, cancelled);
  return extras ? `${count} ${noun} · ${extras}` : `${count} ${noun}`;
}

/** Non-double-counting token composition of one TokenStats snapshot. */
export interface TokenBuckets {
  uncachedInput: number;
  cachedInput: number;
  cacheWrite: number;
  output: number;
  total: number;
}

export function splitTokenBuckets(tokens: TokenStats): TokenBuckets {
  const cachedInput = Math.max(0, isFiniteNumber(tokens.cachedPrompt) ? tokens.cachedPrompt : 0);
  const cacheWrite = Math.max(0, isFiniteNumber(tokens.cacheWrite) ? tokens.cacheWrite : 0);
  const prompt = isFiniteNumber(tokens.prompt) ? tokens.prompt : 0;
  const uncachedInput = Math.max(0, prompt - cachedInput - cacheWrite);
  const output = Math.max(0, isFiniteNumber(tokens.completion) ? tokens.completion : 0);
  return {
    uncachedInput,
    cachedInput,
    cacheWrite,
    output,
    total: uncachedInput + cachedInput + cacheWrite + output,
  };
}

/** Cached prompt share: cachedPrompt / prompt, null when no prompt tokens. */
export function cacheHitRatio(tokens: TokenStats): number | null {
  if (!isFiniteNumber(tokens.prompt) || tokens.prompt <= 0 || !isFiniteNumber(tokens.cachedPrompt)) {
    return null;
  }
  return Math.max(0, Math.min(1, tokens.cachedPrompt / tokens.prompt));
}

export interface TimeSplitRow {
  key: "llm" | "tools" | "stt" | "tts" | "decision";
  label: string;
  ms: number;
}

/** Time components present in the overall summary (count > 0). */
export function timeSplitRows(overall: OverallUsage): TimeSplitRow[] {
  const rows: TimeSplitRow[] = [];
  if (overall.llmCalls > 0) {
    rows.push({ key: "llm", label: "LLM model", ms: overall.llmMs });
  }
  if (overall.toolCalls > 0) {
    rows.push({ key: "tools", label: "Tools", ms: overall.toolMs });
  }
  if (overall.sttRequests > 0) {
    rows.push({ key: "stt", label: "STT", ms: overall.sttMs });
  }
  if (overall.ttsPhrases > 0) {
    rows.push({ key: "tts", label: "TTS first audio", ms: overall.ttsMs });
  }
  if (overall.decisionCalls > 0) {
    rows.push({ key: "decision", label: "Decision", ms: overall.decisionMs });
  }
  return rows;
}
