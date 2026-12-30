import { test } from "node:test";
import assert from "node:assert/strict";
import type { HistoryPage, Message } from "../src/shared/api/backend.ts";
import {
  createChatStore,
  type ChatBackend,
} from "../src/entities/conversation/chatStoreCore.ts";

const AT = "2026-12-30T10:00:00.000Z";

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function message(
  id: string,
  role: Message["role"],
  content: string,
  status: Message["status"] = "completed",
): Message {
  return {
    id,
    role,
    content,
    reasoning: "",
    toolCalls: [],
    status,
    createdAt: AT,
    updatedAt: AT,
    stats: null,
  };
}

function page(messages: Message[], olderCursor = "", newerCursor = ""): HistoryPage {
  return { messages, olderCursor, newerCursor, context: null };
}

function flush(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

class FakeChatBackend implements ChatBackend {
  history: Array<HistoryPage | Promise<HistoryPage>> = [];
  historyCalls: Array<{ cursor: string; direction: string; limit: number }> = [];
  sentTexts: string[] = [];
  onSend: ((text: string) => Promise<string>) | null = null;

  getHistory(cursor: string, direction: string, limit: number): Promise<HistoryPage> {
    this.historyCalls.push({ cursor, direction, limit });
    const next = this.history.shift();
    if (next === undefined) {
      return Promise.reject(new Error("unexpected getHistory call"));
    }
    return Promise.resolve(next);
  }

  sendMessage(text: string): Promise<string> {
    this.sentTexts.push(text);
    return this.onSend ? this.onSend(text) : Promise.resolve("reply-default");
  }

  cancelReply(): Promise<void> {
    return Promise.resolve();
  }
}

async function makeLoadedStore(
  initial: Message[] = [],
): Promise<{ store: ReturnType<typeof createChatStore>; backend: FakeChatBackend }> {
  const backend = new FakeChatBackend();
  backend.history.push(page(initial));
  const store = createChatStore(() => backend);
  await store.getState().loadHistory();
  assert.equal(store.getState().messagesLoaded, true);
  return { store, backend };
}

test("started -> transcript -> done reconciles canonical history without voice duplicates", async () => {
  const { store, backend } = await makeLoadedStore();

  const startedSnapshot = deferred<HistoryPage>();
  backend.history.push(startedSnapshot.promise);
  store.getState().applyReplyEvent({ kind: "started", messageId: "a1" });
  assert.equal(store.getState().streamingMessageId, "a1");

  store.getState().applyVoiceTranscript({ text: "voice hello" });
  assert.deepEqual(
    store.getState().messages.map((item) => item.id),
    ["a1"],
  );
  assert.equal(
    store.getState().messages.some((item) => item.id.startsWith("temp_voice")),
    false,
  );

  startedSnapshot.resolve(
    page([
      message("u1", "user", "voice hello"),
      message("a1", "assistant", "", "pending"),
    ]),
  );
  await flush();
  let state = store.getState();
  assert.deepEqual(
    state.messages.map((item) => item.id),
    ["u1", "a1"],
  );
  assert.equal(state.streamingMessageId, "a1");

  const doneSnapshot = deferred<HistoryPage>();
  backend.history.push(doneSnapshot.promise);
  store.getState().applyReplyEvent({ kind: "done", messageId: "a1", text: "voice answer" });
  assert.equal(store.getState().streamingMessageId, null);

  store.getState().applyVoiceTranscript({ text: "voice hello" });
  state = store.getState();
  assert.deepEqual(
    state.messages.map((item) => item.id),
    ["u1", "a1"],
  );
  assert.equal(state.messages[1].content, "voice answer");

  doneSnapshot.resolve(
    page([
      message("u1", "user", "voice hello"),
      message("a1", "assistant", "voice answer"),
    ]),
  );
  await flush();
  state = store.getState();
  assert.deepEqual(
    state.messages.map((item) => item.id),
    ["u1", "a1"],
  );
  assert.equal(state.messages[1].status, "completed");
  assert.equal(state.streamingMessageId, null);
  assert.equal(state.sending, false);

  const sendDeferred = deferred<string>();
  backend.onSend = () => sendDeferred.promise;
  const accepted = store.getState().sendMessage("next");
  assert.equal(store.getState().sending, true);
  sendDeferred.resolve("a2");
  assert.equal(await accepted, true);
  await flush();
  state = store.getState();
  assert.equal(state.sending, false);
  assert.equal(state.streamingMessageId, "a2");
});

test("started -> failed -> transcript with delayed snapshots keeps one terminal reply and send works", async () => {
  const { store, backend } = await makeLoadedStore();

  const startedSnapshot = deferred<HistoryPage>();
  const terminalSnapshot = deferred<HistoryPage>();
  backend.history.push(startedSnapshot.promise);
  store.getState().applyReplyEvent({ kind: "started", messageId: "a1" });
  store.getState().applyReplyEvent({
    kind: "failed",
    messageId: "a1",
    error: "provider down",
  });
  assert.equal(store.getState().streamingMessageId, null);

  // Real order can deliver the transcript after the terminal event.
  store.getState().applyVoiceTranscript({ text: "voice late" });
  assert.equal(
    store.getState().messages.some((item) => item.content === "voice late"),
    false,
  );

  backend.history.push(terminalSnapshot.promise);
  startedSnapshot.resolve(
    page([
      message("u1", "user", "voice late"),
      message("a1", "assistant", "", "pending"),
    ]),
  );
  await flush();
  let state = store.getState();
  assert.deepEqual(
    state.messages.map((item) => item.id),
    ["u1", "a1"],
  );
  assert.equal(state.messages[1].status, "failed");
  assert.equal(state.streamingMessageId, null);
  assert.equal(state.replyFailures["a1"], "provider down");

  terminalSnapshot.resolve(
    page([
      message("u1", "user", "voice late"),
      message("a1", "assistant", "", "failed"),
    ]),
  );
  await flush();
  state = store.getState();
  assert.deepEqual(
    state.messages.map((item) => item.id),
    ["u1", "a1"],
  );
  assert.equal(state.messages[1].status, "failed");

  store.getState().applyVoiceTranscript({ text: "voice late" });
  assert.deepEqual(
    store.getState().messages.map((item) => item.id),
    ["u1", "a1"],
  );

  backend.onSend = async () => "a2";
  assert.equal(await store.getState().sendMessage("next after fail"), true);
  await flush();
  state = store.getState();
  assert.equal(state.sending, false);
  assert.equal(state.streamingMessageId, "a2");
});

test("silence reconcile shows committed phrases without a reply or duplicates", async () => {
  const { store, backend } = await makeLoadedStore([
    message("u0", "user", "earlier"),
    message("a0", "assistant", "earlier answer"),
  ]);
  const snapshot = page([
    message("u0", "user", "earlier"),
    message("a0", "assistant", "earlier answer"),
    message("u1", "user", "pending phrase"),
    message("u2", "user", "current phrase"),
  ]);

  store.getState().applyVoiceTranscript({ text: "pending phrase" });
  store.getState().applyVoiceTranscript({ text: "current phrase" });
  backend.history.push(snapshot);
  await store.getState().reconcileHistory();
  let state = store.getState();
  assert.deepEqual(
    state.messages.map((item) => item.id),
    ["u0", "a0", "u1", "u2"],
  );
  assert.equal(
    state.messages.some((item) => item.role === "assistant" && item.id !== "a0"),
    false,
  );
  assert.equal(state.messages.some((item) => item.id.startsWith("temp_voice")), false);
  assert.equal(state.streamingMessageId, null);

  backend.history.push(snapshot);
  await store.getState().reconcileHistory();
  state = store.getState();
  assert.deepEqual(
    state.messages.map((item) => item.id),
    ["u0", "a0", "u1", "u2"],
  );
});

test("silence reconcile waits for a streaming reply terminal event without phantoms", async () => {
  const base = [
    message("u0", "user", "earlier"),
    message("a0", "assistant", "earlier answer"),
  ];
  const { store, backend } = await makeLoadedStore(base);
  const startedSnapshot = deferred<HistoryPage>();
  backend.history.push(startedSnapshot.promise);
  store.getState().applyReplyEvent({ kind: "started", messageId: "a1" });
  startedSnapshot.resolve(
    page([
      ...base,
      message("u1", "user", "voice ask"),
      message("a1", "assistant", "", "pending"),
    ]),
  );
  await flush();
  assert.equal(store.getState().streamingMessageId, "a1");

  const callsBeforeSilence = backend.historyCalls.length;
  await store.getState().reconcileHistory();
  assert.equal(backend.historyCalls.length, callsBeforeSilence);

  const cancelledSnapshot = deferred<HistoryPage>();
  backend.history.push(cancelledSnapshot.promise);
  store.getState().applyReplyEvent({ kind: "cancelled", messageId: "a1" });
  assert.equal(store.getState().streamingMessageId, null);
  assert.equal(backend.historyCalls.length, callsBeforeSilence + 1);

  cancelledSnapshot.resolve(
    page([
      ...base,
      message("u1", "user", "voice ask"),
      message("a1", "assistant", "", "cancelled"),
      message("u2", "user", "pending phrase"),
      message("u3", "user", "current phrase"),
    ]),
  );
  await flush();
  const state = store.getState();
  assert.deepEqual(
    state.messages.map((item) => item.id),
    ["u0", "a0", "u1", "a1", "u2", "u3"],
  );
  assert.equal(new Set(state.messages.map((item) => item.id)).size, state.messages.length);
  assert.equal(state.streamingMessageId, null);
});

test("silence reconcile coalesces behind an in-flight fetch and refetches after commit", async () => {
  const { store, backend } = await makeLoadedStore([
    message("u0", "user", "earlier"),
    message("a0", "assistant", "earlier answer"),
  ]);
  const staleSnapshot = deferred<HistoryPage>();
  const committedSnapshot = deferred<HistoryPage>();
  backend.history.push(staleSnapshot.promise);
  backend.history.push(committedSnapshot.promise);

  store.getState().applyReplyEvent({
    kind: "done",
    messageId: "a0",
    text: "earlier answer",
  });
  assert.equal(backend.historyCalls.length, 2);
  await store.getState().reconcileHistory();
  assert.equal(backend.historyCalls.length, 2);

  staleSnapshot.resolve(
    page([
      message("u0", "user", "earlier"),
      message("a0", "assistant", "earlier answer"),
    ]),
  );
  await flush();
  assert.equal(backend.historyCalls.length, 3);

  committedSnapshot.resolve(
    page([
      message("u0", "user", "earlier"),
      message("a0", "assistant", "earlier answer"),
      message("u1", "user", "pending phrase"),
      message("u2", "user", "current phrase"),
    ]),
  );
  await flush();
  const state = store.getState();
  assert.deepEqual(
    state.messages.map((item) => item.id),
    ["u0", "a0", "u1", "u2"],
  );
  assert.equal(new Set(state.messages.map((item) => item.id)).size, state.messages.length);
});

test("silence reconcile requested during the initial load runs after it settles", async () => {
  const backend = new FakeChatBackend();
  const initialSnapshot = deferred<HistoryPage>();
  const committedSnapshot = deferred<HistoryPage>();
  backend.history.push(initialSnapshot.promise);
  backend.history.push(committedSnapshot.promise);
  const store = createChatStore(() => backend);

  const load = store.getState().loadHistory();
  assert.equal(store.getState().loadingMessages, true);
  await store.getState().reconcileHistory();
  assert.equal(backend.historyCalls.length, 1);

  initialSnapshot.resolve(
    page([
      message("u0", "user", "earlier"),
      message("a0", "assistant", "earlier answer"),
    ]),
  );
  await load;
  await flush();
  assert.equal(backend.historyCalls.length, 2);

  committedSnapshot.resolve(
    page([
      message("u0", "user", "earlier"),
      message("a0", "assistant", "earlier answer"),
      message("u1", "user", "pending phrase"),
      message("u2", "user", "current phrase"),
    ]),
  );
  await flush();
  const state = store.getState();
  assert.equal(state.messagesLoaded, true);
  assert.deepEqual(
    state.messages.map((item) => item.id),
    ["u0", "a0", "u1", "u2"],
  );
});

test("delayed started snapshot does not clobber a newer send after terminal", async () => {
  const { store, backend } = await makeLoadedStore();

  const delayedSnapshot = deferred<HistoryPage>();
  backend.history.push(delayedSnapshot.promise);
  store.getState().applyReplyEvent({ kind: "started", messageId: "a1" });
  store.getState().applyReplyEvent({
    kind: "done",
    messageId: "a1",
    text: "first done",
  });
  assert.equal(store.getState().streamingMessageId, null);

  backend.onSend = async () => "a2";
  assert.equal(await store.getState().sendMessage("second"), true);
  await flush();
  let state = store.getState();
  assert.equal(state.sending, false);
  assert.equal(state.streamingMessageId, "a2");
  assert.equal(
    state.messages.some((item) => item.content === "second" && item.role === "user"),
    true,
  );

  delayedSnapshot.resolve(
    page([
      message("u1", "user", "first"),
      message("a1", "assistant", "first done"),
    ]),
  );
  await flush();
  state = store.getState();
  assert.equal(state.streamingMessageId, "a2");
  assert.equal(state.sending, false);
  assert.equal(
    state.messages.some((item) => item.id === "u1"),
    false,
  );
  assert.equal(
    state.messages.some((item) => item.content === "second" && item.role === "user"),
    true,
  );
  assert.equal(backend.history.length, 0);
});
