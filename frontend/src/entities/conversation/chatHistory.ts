import type { Message } from "../../shared/api/backend";
import { mergeActivityIndex } from "./messageActivity.ts";

function isTerminalStatus(status: Message["status"]): boolean {
  return status === "completed" || status === "failed" || status === "cancelled";
}

function mergeStreamText(snapshot: string, live: string): string {
  if (live.startsWith(snapshot)) {
    return live;
  }
  if (snapshot.startsWith(live)) {
    return snapshot;
  }
  return snapshot + live;
}

/** Reconciles an authoritative snapshot message with its live stream copy. */
export function mergeLiveMessage(
  snapshot: Message,
  live: Message,
  liveTouched: boolean,
): Message {
  const snapshotTerminal = isTerminalStatus(snapshot.status);
  const liveTerminal = isTerminalStatus(live.status);
  if (snapshotTerminal && !liveTerminal) {
    return snapshot;
  }
  if (liveTerminal && !snapshotTerminal) {
    return live;
  }
  if (snapshotTerminal && liveTerminal) {
    return liveTouched ? live : snapshot;
  }

  const content = mergeStreamText(snapshot.content, live.content);
  const reasoning = mergeStreamText(snapshot.reasoning, live.reasoning);
  const toolCalls =
    live.toolCalls.length > 0 && (liveTouched || snapshot.toolCalls.length === 0)
      ? live.toolCalls
      : snapshot.toolCalls;
  const activity = mergeActivityIndex(snapshot.activity, live.activity, liveTouched);
  const status = liveTouched ? live.status : snapshot.status;
  const stats = snapshot.stats ?? live.stats;
  const updatedAt = live.updatedAt > snapshot.updatedAt ? live.updatedAt : snapshot.updatedAt;
  if (
    content === snapshot.content &&
    reasoning === snapshot.reasoning &&
    toolCalls === snapshot.toolCalls &&
    activity === snapshot.activity &&
    status === snapshot.status &&
    stats === snapshot.stats &&
    updatedAt === snapshot.updatedAt
  ) {
    return snapshot;
  }
  return {
    ...snapshot,
    content,
    reasoning,
    toolCalls,
    ...(activity !== undefined ? { activity } : {}),
    status,
    stats,
    updatedAt,
  };
}

/**
 * Merges a fetched snapshot with the live view: same-id messages reconcile
 * their streamed prefix/deltas, and only live-only messages touched during the
 * fetch are carried over.
 */
export function mergeSnapshotMessages(
  snapshotMessages: readonly Message[],
  currentMessages: readonly Message[],
  liveTouchedAfter: (id: string) => boolean,
): Message[] {
  const snapshotIds = new Set(snapshotMessages.map((message) => message.id));
  const currentById = new Map(currentMessages.map((message) => [message.id, message]));
  const merged = snapshotMessages.map((message) => {
    const live = currentById.get(message.id);
    return live ? mergeLiveMessage(message, live, liveTouchedAfter(message.id)) : message;
  });
  const result = [...merged];
  let liveRun: Message[] = [];
  for (const message of currentMessages) {
    if (snapshotIds.has(message.id)) {
      if (liveRun.length > 0) {
        const index = result.findIndex((item) => item.id === message.id);
        if (index >= 0) {
          result.splice(index, 0, ...liveRun);
        } else {
          result.push(...liveRun);
        }
        liveRun = [];
      }
      continue;
    }
    if (liveTouchedAfter(message.id)) {
      liveRun.push(message);
    }
  }
  if (liveRun.length > 0) {
    result.push(...liveRun);
  }
  return result;
}

/** Assistant reply that is still pending/streaming in a stored snapshot. */
export function streamingAssistantId(messages: readonly Message[]): string | null {
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    const message = messages[index];
    if (
      message.role === "assistant" &&
      (message.status === "pending" || message.status === "streaming")
    ) {
      return message.id;
    }
  }
  return null;
}

/**
 * Reconciles the newest history page into the loaded window: messages before
 * the overlap stay, snapshot messages replace/merge their live copies, and only
 * live-touched extra messages are kept. Dropped keys (optimistic placeholders)
 * are removed once the authoritative snapshot arrived.
 */
export function mergeReconcileMessages(
  snapshotMessages: readonly Message[],
  currentMessages: readonly Message[],
  liveTouchedAfter: (id: string) => boolean,
  droppedKeys: ReadonlySet<string>,
): Message[] {
  const snapshotById = new Map(snapshotMessages.map((message) => [message.id, message]));
  const firstSnapshotIndex = currentMessages.findIndex((message) =>
    snapshotById.has(message.id),
  );
  const prefixSource =
    firstSnapshotIndex >= 0
      ? currentMessages.slice(0, firstSnapshotIndex)
      : currentMessages;
  const prefix = prefixSource.filter((message) => !droppedKeys.has(message.id));
  const prefixKeys = new Set(prefix.map((message) => message.id));
  const liveOnly = currentMessages.filter(
    (message) =>
      !snapshotById.has(message.id) &&
      !prefixKeys.has(message.id) &&
      !droppedKeys.has(message.id) &&
      liveTouchedAfter(message.id),
  );
  const currentById = new Map(currentMessages.map((message) => [message.id, message]));
  const mergedSnapshot = snapshotMessages.map((snapshot) => {
    const live = currentById.get(snapshot.id);
    return live ? mergeLiveMessage(snapshot, live, liveTouchedAfter(snapshot.id)) : snapshot;
  });
  const seen = new Set<string>();
  const result: Message[] = [];
  for (const message of [...prefix, ...mergedSnapshot, ...liveOnly]) {
    if (seen.has(message.id)) {
      continue;
    }
    seen.add(message.id);
    result.push(message);
  }
  return result;
}
