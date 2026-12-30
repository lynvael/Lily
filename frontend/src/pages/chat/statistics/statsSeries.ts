// Per-reply series and tool aggregation derived from message stats (pure, no React).

import type { Message, MessageStatus } from "../../../shared/api/backend";

function isFiniteNumber(value: number | null | undefined): value is number {
  return typeof value === "number" && Number.isFinite(value);
}

/** Per-reply point derived from an assistant message that carries stats. */
export interface ReplySeriesPoint {
  id: string;
  /** 1-based index among assistant replies of the dialogue. */
  ordinal: number;
  profileId: string;
  model: string;
  status: MessageStatus;
  tokensTotal?: number;
  promptTokens?: number;
  completionTokens?: number;
  costMicros?: number;
  contextTokens?: number;
  contextWindow: number;
  wallMs: number;
  decodeTokensPerSecond?: number;
}

/**
 * Per-reply series for the activity chart; messages without stats are skipped.
 * `ordinals` maps assistant message id → 1-based assistant-reply index (all
 * assistant messages, including stats-less ones); without it, index is counted
 * from the messages array directly.
 */
export function replySeries(
  messages: Message[],
  ordinals?: ReadonlyMap<string, number>,
): ReplySeriesPoint[] {
  const points: ReplySeriesPoint[] = [];
  let assistantReplies = 0;
  for (const message of messages) {
    if (message.role !== "assistant") {
      continue;
    }
    assistantReplies += 1;
    const ordinal = ordinals?.get(message.id) ?? assistantReplies;
    const stats = message.stats;
    if (!stats) {
      continue;
    }
    const tokens = stats.tokens;
    const tokensTotal =
      tokens != null
        ? isFiniteNumber(tokens.total)
          ? tokens.total
          : tokens.prompt + tokens.completion
        : undefined;
    points.push({
      id: message.id,
      ordinal,
      profileId: stats.profileId,
      model: stats.model,
      status: message.status,
      ...(tokensTotal !== undefined && isFiniteNumber(tokensTotal) ? { tokensTotal } : {}),
      ...(tokens != null && isFiniteNumber(tokens.prompt) ? { promptTokens: tokens.prompt } : {}),
      ...(tokens != null && isFiniteNumber(tokens.completion)
        ? { completionTokens: tokens.completion }
        : {}),
      ...(isFiniteNumber(stats.costMicros) ? { costMicros: stats.costMicros } : {}),
      ...(isFiniteNumber(stats.contextTokens) ? { contextTokens: stats.contextTokens } : {}),
      contextWindow: stats.contextWindow,
      wallMs: stats.wallMs,
      ...(isFiniteNumber(stats.decodeTokensPerSecond)
        ? { decodeTokensPerSecond: stats.decodeTokensPerSecond }
        : {}),
    });
  }
  return points;
}

export interface ToolUsageRow {
  name: string;
  count: number;
  failed: number;
  totalMs: number;
}

/** Per-tool aggregation across message-level stats (names come only from messages). */
export function aggregateToolUsage(messages: Message[]): ToolUsageRow[] {
  const rows = new Map<string, ToolUsageRow>();
  for (const message of messages) {
    if (message.role !== "assistant" || !message.stats) {
      continue;
    }
    for (const tool of message.stats.toolCalls ?? []) {
      const name = tool.name.trim() || "tool";
      const row = rows.get(name) ?? { name, count: 0, failed: 0, totalMs: 0 };
      row.count += isFiniteNumber(tool.count) ? tool.count : 0;
      row.failed += isFiniteNumber(tool.failed) ? tool.failed : 0;
      row.totalMs += isFiniteNumber(tool.totalMs) ? tool.totalMs : 0;
      rows.set(name, row);
    }
  }
  return [...rows.values()].sort((left, right) => {
    if (right.count !== left.count) {
      return right.count - left.count;
    }
    return left.name.localeCompare(right.name);
  });
}
