import { test } from "node:test";
import assert from "node:assert/strict";
import type {
  ConversationCreatedEvent,
  ConversationSummary,
  Message,
  ReplyEventDTO,
} from "../src/lib/backend.ts";
import {
  isConversationMove,
  isStaleMovedReplyEvent,
  mergeSnapshotMessages,
  moveActivationView,
  planConversationMove,
  snapshotLoadFailure,
  streamingAssistantId,
  type ConversationMoveState,
} from "../src/stores/chatMove.ts";
import { applyReplyEventToMessages } from "../src/stores/replyEvent.ts";

const NOW = "2026-12-27T10:00:00.000Z";
const CREATED = "2026-12-27T09:00:00.000Z";

function makeMessage(
  id: string,
  role: "user" | "assistant",
  overrides: Partial<Message> = {},
): Message {
  return {
    id,
    role,
    content: "",
    reasoning: "",
    toolCalls: [],
    status: role === "assistant" ? "streaming" : "completed",
    createdAt: CREATED,
    updatedAt: CREATED,
    stats: null,
    ...overrides,
  };
}

function makeState(overrides: Partial<ConversationMoveState> = {}): ConversationMoveState {
  return {
    activeConversationId: "origin",
    pendingConversationId: null,
    selectionTargetId: "origin",
    voiceTurnConversationId: null,
    conversations: [
      { id: "origin", title: "Origin", updatedAt: CREATED },
      { id: "other", title: "Other", updatedAt: CREATED },
    ],
    failedSends: {},
    ...overrides,
  };
}

function makeMoveEvent(
  overrides: Partial<ConversationCreatedEvent> = {},
): ConversationCreatedEvent {
  return {
    conversationId: "dest",
    title: "Moved topic",
    messageId: "reply-1",
    userMessageIds: ["user-1"],
    originConversationId: "origin",
    messages: [
      makeMessage("user-1", "user"),
      makeMessage("reply-1", "assistant"),
    ],
    ...overrides,
  };
}

test("legacy conversation.created without move fields is not a move", () => {
  assert.equal(isConversationMove({ conversationId: "dest", title: "Topic" }), false);
  assert.equal(
    isConversationMove({ conversationId: "dest", title: "Topic", messageId: "reply-1" }),
    true,
  );
  assert.equal(
    isConversationMove({ conversationId: "dest", title: "Topic", messages: [] }),
    true,
  );
  const plan = planConversationMove(
    makeState(),
    { conversationId: "dest", title: "Topic" },
    { seenDestinationIds: new Set(), now: NOW },
  );
  assert.deepEqual(plan, { kind: "not-move" });
});

test("duplicate move notifications for the same destination are ignored", () => {
  const plan = planConversationMove(makeState(), makeMoveEvent(), {
    seenDestinationIds: new Set(["dest"]),
    now: NOW,
  });
  assert.deepEqual(plan, { kind: "duplicate" });
});

test("active origin move installs the snapshot, preserves reply streaming and transfers voice turn", () => {
  const event = makeMoveEvent();
  const state = makeState({ voiceTurnConversationId: "origin" });
  const plan = planConversationMove(state, event, {
    seenDestinationIds: new Set(),
    now: NOW,
  });

  assert.equal(plan.kind, "move");
  if (plan.kind !== "move") {
    return;
  }
  assert.equal(plan.activatesDestination, true);
  assert.equal(plan.destinationId, "dest");
  assert.equal(plan.originId, "origin");
  assert.equal(plan.streamingMessageId, "reply-1");
  assert.deepEqual(
    plan.messages?.map((message) => message.id),
    ["user-1", "reply-1"],
  );
  assert.equal(plan.messages?.includes(event.messages![0]), true);
  assert.equal(plan.voiceTurnConversationId, "dest");
  assert.equal(plan.navigationTargetId, "dest");
  assert.equal(plan.invalidateSelection, true);
  assert.equal(plan.tombstoneOriginId, null);
  assert.deepEqual(
    plan.conversations.map((conversation) => conversation.id),
    ["dest", "origin", "other"],
  );
  assert.equal(plan.conversations[0].title, "Moved topic");
  assert.equal(plan.conversations[0].updatedAt, CREATED);
});

test("move snapshot replaces optimistic messages and drops older origin history", () => {
  const event = makeMoveEvent({
    messages: [
      makeMessage("user-authoritative", "user", { content: "hello" }),
      makeMessage("reply-1", "assistant", { content: "partial" }),
    ],
  });
  const plan = planConversationMove(makeState(), event, {
    seenDestinationIds: new Set(),
    now: NOW,
  });

  assert.equal(plan.kind, "move");
  if (plan.kind !== "move") {
    return;
  }
  assert.deepEqual(
    plan.messages?.map((message) => message.id),
    ["user-authoritative", "reply-1"],
  );
  assert.equal(
    plan.messages?.some((message) => message.id.startsWith("temp_voice_")),
    false,
  );
});

test("auto-deleted origin is tombstoned and removed from sidebar, retention and pending selection", () => {
  const state = makeState({
    pendingConversationId: "origin",
    selectionTargetId: "origin",
    failedSends: {
      origin: { conversationId: "origin", text: "not sent", error: "boom" },
      other: { conversationId: "other", text: "kept", error: "still there" },
    },
  });
  const plan = planConversationMove(
    state,
    makeMoveEvent({ originDeleted: true }),
    { seenDestinationIds: new Set(), now: NOW },
  );

  assert.equal(plan.kind, "move");
  if (plan.kind !== "move") {
    return;
  }
  assert.equal(plan.tombstoneOriginId, "origin");
  assert.deepEqual(
    plan.conversations.map((conversation) => conversation.id),
    ["dest", "other"],
  );
  assert.deepEqual(Object.keys(plan.failedSends), ["other"]);
  assert.equal(plan.pendingConversationId, null);
  assert.equal(plan.navigationTargetId, null);
  assert.equal(plan.invalidateSelection, true);
  assert.equal(state.failedSends.origin.text, "not sent");
});

test("background move never steals focus and only updates sidebar membership and tombstones", () => {
  const state = makeState({
    activeConversationId: "other",
    selectionTargetId: "other",
  });
  const plan = planConversationMove(state, makeMoveEvent({ originDeleted: true }), {
    seenDestinationIds: new Set(),
    now: NOW,
  });

  assert.equal(plan.kind, "move");
  if (plan.kind !== "move") {
    return;
  }
  assert.equal(plan.activatesDestination, false);
  assert.equal(plan.messages, null);
  assert.equal(plan.streamingMessageId, null);
  assert.equal(plan.navigationTargetId, "other");
  assert.equal(plan.invalidateSelection, false);
  assert.equal(plan.tombstoneOriginId, "origin");
  assert.deepEqual(
    plan.conversations.map((conversation) => conversation.id),
    ["dest", "other"],
  );
});

test("a stale selection target does not block activation or strand a deleted origin", () => {
  const state = makeState({
    activeConversationId: "origin",
    pendingConversationId: null,
    selectionTargetId: "other",
  });
  const plan = planConversationMove(state, makeMoveEvent({ originDeleted: true }), {
    seenDestinationIds: new Set(),
    now: NOW,
  });

  assert.equal(plan.kind, "move");
  if (plan.kind !== "move") {
    return;
  }
  assert.equal(plan.activatesDestination, true);
  assert.equal(plan.tombstoneOriginId, "origin");
  assert.equal(plan.navigationTargetId, "dest");
  assert.equal(plan.invalidateSelection, true);
  assert.equal(plan.pendingConversationId, null);
  assert.equal(plan.streamingMessageId, "reply-1");
  assert.deepEqual(
    plan.conversations.map((conversation) => conversation.id),
    ["dest", "other"],
  );
  assert.deepEqual(
    plan.messages?.map((message) => message.id),
    ["user-1", "reply-1"],
  );
});

test("a newer guarded navigation from the active origin keeps focus off the destination", () => {
  const state = makeState({
    pendingConversationId: "other",
    selectionTargetId: "other",
  });
  const plan = planConversationMove(state, makeMoveEvent(), {
    seenDestinationIds: new Set(),
    now: NOW,
  });

  assert.equal(plan.kind, "move");
  if (plan.kind !== "move") {
    return;
  }
  assert.equal(plan.activatesDestination, false);
  assert.equal(plan.messages, null);
  assert.equal(plan.navigationTargetId, "other");
  assert.equal(plan.pendingConversationId, "other");
  assert.equal(plan.invalidateSelection, false);
  assert.deepEqual(
    plan.conversations.map((conversation) => conversation.id),
    ["dest", "origin", "other"],
  );
});

test("surviving origin keeps its sidebar entry", () => {
  const plan = planConversationMove(makeState(), makeMoveEvent(), {
    seenDestinationIds: new Set(),
    now: NOW,
  });

  assert.equal(plan.kind, "move");
  if (plan.kind !== "move") {
    return;
  }
  assert.equal(plan.originDeleted, false);
  assert.equal(plan.tombstoneOriginId, null);
  assert.equal(
    plan.conversations.some((conversation) => conversation.id === "origin"),
    true,
  );
});

test("move metadata without a snapshot still preserves the reply id for streaming", () => {
  const event = makeMoveEvent();
  delete event.messages;
  const plan = planConversationMove(makeState(), event, {
    seenDestinationIds: new Set(),
    now: NOW,
  });

  assert.equal(plan.kind, "move");
  if (plan.kind !== "move") {
    return;
  }
  assert.equal(plan.messages, null);
  assert.equal(plan.streamingMessageId, "reply-1");
});

test("snapshot-less move keeps the live prefix and optimistic batch visible while loading", () => {
  const event = makeMoveEvent();
  delete event.messages;
  const plan = planConversationMove(makeState(), event, {
    seenDestinationIds: new Set(),
    now: NOW,
  });
  assert.equal(plan.kind, "move");
  if (plan.kind !== "move") {
    return;
  }

  const live = [
    makeMessage("temp_voice_1", "user", { content: "hi" }),
    makeMessage("reply-1", "assistant", { content: "Hel" }),
  ];
  const view = moveActivationView(
    { messages: live, streamingMessageId: "reply-1" },
    plan,
  );

  assert.equal(plan.activatesDestination, true);
  assert.equal(plan.messages, null);
  assert.equal(view.messages, live);
  assert.deepEqual(
    view.messages.map((message) => message.id),
    ["temp_voice_1", "reply-1"],
  );
  assert.equal(view.messages[1].content, "Hel");
  assert.equal(view.messagesLoaded, true);
  assert.equal(view.loadingMessages, false);
  assert.equal(view.streamingMessageId, "reply-1");
});

test("snapshot-less load merges a delta into the snapshot without losing the persisted prefix", () => {
  const snapshot = [
    makeMessage("user-real", "user", { content: "hi" }),
    makeMessage("reply-1", "assistant", { content: "Hel" }),
  ];

  const liveBeforeDelta = [
    makeMessage("temp_voice_1", "user", { content: "hi" }),
    makeMessage("reply-1", "assistant", { content: "Hel" }),
  ];
  const liveAfterDelta = applyReplyEventToMessages(
    liveBeforeDelta,
    {
      kind: "delta",
      conversationId: "dest",
      messageId: "reply-1",
      delta: "lo",
    },
    "2026-12-27T10:00:05.000Z",
  );
  const merged = mergeSnapshotMessages(
    snapshot,
    liveAfterDelta,
    (id) => id === "reply-1",
  );

  assert.deepEqual(
    merged.map((message) => message.id),
    ["user-real", "reply-1"],
  );
  assert.equal(merged[0].content, "hi");
  assert.equal(merged[1].content, "Hello");

  // A delta-only live copy (the post-wipe race) still preserves the prefix.
  const deltaOnly = [makeMessage("reply-1", "assistant", { content: "lo" })];
  const mergedDeltaOnly = mergeSnapshotMessages(
    snapshot,
    deltaOnly,
    (id) => id === "reply-1",
  );
  assert.equal(mergedDeltaOnly[1].content, "Hello");
});

test("snapshot-less load failure retains the live prefix and optimistic batch", () => {
  const event = makeMoveEvent();
  delete event.messages;
  const plan = planConversationMove(makeState(), event, {
    seenDestinationIds: new Set(),
    now: NOW,
  });
  assert.equal(plan.kind, "move");
  if (plan.kind !== "move") {
    return;
  }

  const live = [
    makeMessage("temp_voice_1", "user", { content: "hi" }),
    makeMessage("reply-1", "assistant", { content: "Hel" }),
  ];
  const view = moveActivationView(
    { messages: live, streamingMessageId: "reply-1" },
    plan,
  );
  const failure = snapshotLoadFailure(
    { messages: view.messages, messagesLoaded: view.messagesLoaded },
    "network down",
  );

  assert.equal(failure.messages, live);
  assert.deepEqual(
    failure.messages.map((message) => message.id),
    ["temp_voice_1", "reply-1"],
  );
  assert.equal(failure.messagesLoaded, true);
  assert.equal(failure.historyError, null);
  assert.equal(failure.historyBanner, false);

  const emptyFailure = snapshotLoadFailure(
    { messages: [], messagesLoaded: false },
    "network down",
  );
  assert.equal(emptyFailure.messagesLoaded, false);
  assert.equal(emptyFailure.historyError, "network down");
  assert.equal(emptyFailure.historyBanner, true);
});

test("streamingAssistantId recovers a pending or streaming assistant from a snapshot", () => {
  const completed = makeMessage("done", "assistant", { status: "completed" });
  const streaming = makeMessage("streaming", "assistant", { status: "streaming" });
  const pending = makeMessage("pending", "assistant", { status: "pending" });

  assert.equal(streamingAssistantId([completed, makeMessage("user", "user")]), null);
  assert.equal(streamingAssistantId([completed, streaming]), "streaming");
  assert.equal(streamingAssistantId([streaming, pending]), "pending");
  // A snapshot without messageId still recovers the reply id from messages.
  const event = makeMoveEvent();
  delete event.messageId;
  const plan = planConversationMove(makeState(), event, {
    seenDestinationIds: new Set(),
    now: NOW,
  });
  assert.equal(plan.kind, "move");
  if (plan.kind === "move") {
    assert.equal(plan.streamingMessageId, "reply-1");
  }
});

test("stale origin reply events for a moved reply are ignored, destination events apply", () => {
  const moved = new Map([["reply-1", "origin"]]);
  const buildEvent = (
    conversationId: string,
    kind: ReplyEventDTO["kind"] = "delta",
  ): ReplyEventDTO =>
    kind === "delta"
      ? { kind, conversationId, messageId: "reply-1", delta: " more" }
      : { kind: "done", conversationId, messageId: "reply-1", text: "final" };

  assert.equal(
    isStaleMovedReplyEvent(buildEvent("origin"), moved),
    true,
  );
  assert.equal(
    isStaleMovedReplyEvent(buildEvent("dest"), moved),
    false,
  );
  assert.equal(
    isStaleMovedReplyEvent(
      { conversationId: "origin", messageId: "reply-other" },
      moved,
    ),
    false,
  );
  assert.equal(
    isStaleMovedReplyEvent({ conversationId: "origin", messageId: "" }, moved),
    false,
  );

  const snapshot = [makeMessage("user-1", "user"), makeMessage("reply-1", "assistant")];
  const updated = applyReplyEventToMessages(
    snapshot,
    buildEvent("dest"),
    "2026-12-27T10:00:05.000Z",
  );
  assert.equal(updated[1].content, " more");
  assert.equal(updated[1].status, "streaming");
  assert.equal(updated.length, 2);
});

test("destination summary keeps existing updatedAt when the event carries no snapshot", () => {
  const conversations: ConversationSummary[] = [
    { id: "dest", title: "Old title", updatedAt: "2026-12-26T00:00:00.000Z" },
    { id: "origin", title: "Origin", updatedAt: CREATED },
  ];
  const event = makeMoveEvent();
  delete event.messages;
  const plan = planConversationMove(
    makeState({ conversations }),
    event,
    { seenDestinationIds: new Set(), now: NOW },
  );

  assert.equal(plan.kind, "move");
  if (plan.kind !== "move") {
    return;
  }
  assert.equal(plan.conversations[0].id, "dest");
  assert.equal(plan.conversations[0].title, "Moved topic");
  assert.equal(plan.conversations[0].updatedAt, "2026-12-26T00:00:00.000Z");
});
