import type {
  ConversationCreatedEvent,
  ConversationSummary,
  Message,
  ReplyEventDTO,
} from "../lib/backend";
import { mergeActivityIndex } from "./messageActivity.ts";

export interface FailedSendRetention {
  conversationId: string;
  text: string;
  error: string;
}

export interface ConversationMoveState {
  activeConversationId: string | null;
  pendingConversationId: string | null;
  selectionTargetId: string | null;
  voiceTurnConversationId: string | null;
  conversations: ConversationSummary[];
  failedSends: Record<string, FailedSendRetention>;
}

export interface ConversationMoveOptions {
  seenDestinationIds: ReadonlySet<string>;
  now: string;
}

export type ConversationMovePlan =
  | { kind: "not-move" }
  | { kind: "duplicate" }
  | {
      kind: "move";
      destinationId: string;
      originId: string;
      title: string;
      originDeleted: boolean;
      activatesDestination: boolean;
      messages: Message[] | null;
      streamingMessageId: string | null;
      conversations: ConversationSummary[];
      tombstoneOriginId: string | null;
      failedSends: Record<string, FailedSendRetention>;
      pendingConversationId: string | null;
      navigationTargetId: string | null;
      invalidateSelection: boolean;
      voiceTurnConversationId: string | null;
    };

export type MoveConversationPlan = Extract<ConversationMovePlan, { kind: "move" }>;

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
 * fetch (not the replaced optimistic batch) are carried over.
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

export interface MoveActivationHost {
  messages: Message[];
  streamingMessageId: string | null;
}

export interface MoveActivationView {
  messages: Message[];
  messagesLoaded: boolean;
  loadingMessages: boolean;
  streamingMessageId: string | null;
}

/**
 * Destination view for an active move. A snapshot installs authoritatively; a
 * snapshot-less (voice) move keeps the live prefix and optimistic batch visible
 * while the authoritative history load merges into them.
 */
export function moveActivationView(
  host: MoveActivationHost,
  plan: MoveConversationPlan,
): MoveActivationView {
  if (plan.messages !== null) {
    return {
      messages: plan.messages,
      messagesLoaded: true,
      loadingMessages: false,
      streamingMessageId: plan.streamingMessageId,
    };
  }
  return {
    messages: host.messages,
    messagesLoaded: true,
    loadingMessages: false,
    streamingMessageId: plan.streamingMessageId ?? host.streamingMessageId,
  };
}

export interface SnapshotLoadFailure {
  messages: Message[];
  messagesLoaded: boolean;
  historyError: string | null;
  historyBanner: boolean;
}

/**
 * A load failure keeps already-visible live content (snapshot-less move) and
 * reports a non-history banner; an empty view keeps the retry state.
 */
export function snapshotLoadFailure(
  current: { messages: Message[]; messagesLoaded: boolean },
  message: string,
): SnapshotLoadFailure {
  if (current.messagesLoaded) {
    return {
      messages: current.messages,
      messagesLoaded: true,
      historyError: null,
      historyBanner: false,
    };
  }
  return {
    messages: current.messages,
    messagesLoaded: false,
    historyError: message,
    historyBanner: true,
  };
}

export function isConversationMove(event: ConversationCreatedEvent): boolean {
  return Boolean(event.messageId) || Array.isArray(event.messages);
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

/** Late events that still carry the origin owner are stale for a moved reply. */
export function isStaleMovedReplyEvent(
  event: Pick<ReplyEventDTO, "conversationId" | "messageId">,
  movedReplyOrigins: ReadonlyMap<string, string>,
): boolean {
  if (!event.messageId) {
    return false;
  }
  return movedReplyOrigins.get(event.messageId) === event.conversationId;
}

export function planConversationMove(
  state: ConversationMoveState,
  event: ConversationCreatedEvent,
  options: ConversationMoveOptions,
): ConversationMovePlan {
  if (!isConversationMove(event)) {
    return { kind: "not-move" };
  }
  if (options.seenDestinationIds.has(event.conversationId)) {
    return { kind: "duplicate" };
  }

  const destinationId = event.conversationId;
  const originId = event.originConversationId ?? "";
  const originDeleted = event.originDeleted === true;
  const snapshot = Array.isArray(event.messages)
    ? event.messages.filter((message) => message.role !== "system")
    : null;
  const activatesDestination =
    originId !== "" &&
    state.activeConversationId === originId &&
    state.pendingConversationId === null;

  const lastMessage =
    snapshot && snapshot.length > 0 ? snapshot[snapshot.length - 1] : undefined;
  const existingDestination = state.conversations.find(
    (conversation) => conversation.id === destinationId,
  );
  const destinationSummary: ConversationSummary = {
    id: destinationId,
    title: event.title,
    updatedAt: lastMessage?.updatedAt ?? existingDestination?.updatedAt ?? options.now,
  };
  let conversations = [
    destinationSummary,
    ...state.conversations.filter((conversation) => conversation.id !== destinationId),
  ];
  if (originDeleted && originId !== "") {
    conversations = conversations.filter((conversation) => conversation.id !== originId);
  }

  let failedSends = state.failedSends;
  if (originDeleted && originId !== "" && originId in state.failedSends) {
    failedSends = { ...state.failedSends };
    delete failedSends[originId];
  }

  const pendingDeleted = originDeleted && state.pendingConversationId === originId;
  const cancelledNavigation = originDeleted && state.selectionTargetId === originId;
  const pendingConversationId = pendingDeleted ? null : state.pendingConversationId;
  const navigationTargetId = activatesDestination
    ? destinationId
    : cancelledNavigation
      ? null
      : state.selectionTargetId;
  const voiceTurnConversationId =
    originId !== "" && state.voiceTurnConversationId === originId
      ? destinationId
      : state.voiceTurnConversationId;

  return {
    kind: "move",
    destinationId,
    originId,
    title: event.title,
    originDeleted,
    activatesDestination,
    messages: activatesDestination ? snapshot : null,
    streamingMessageId: activatesDestination
      ? event.messageId || streamingAssistantId(snapshot ?? [])
      : null,
    conversations,
    tombstoneOriginId: originDeleted && originId !== "" ? originId : null,
    failedSends,
    pendingConversationId,
    navigationTargetId,
    invalidateSelection: activatesDestination || pendingDeleted || cancelledNavigation,
    voiceTurnConversationId,
  };
}
