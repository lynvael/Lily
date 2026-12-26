import { test } from "node:test";
import assert from "node:assert/strict";
import {
  createStatsResource,
  type StatsResourceState,
} from "../src/features/chat/statsResource.ts";

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function makeResource<T>(
  fetcher: (conversationId: string) => Promise<T>,
  initial: StatsResourceState<T> = { data: null, loading: true, error: null },
) {
  let state = initial;
  const controller = createStatsResource<T>(
    fetcher,
    (update) => {
      state = update(state);
    },
    (caught) => (caught instanceof Error && caught.message ? caught.message : "Unknown error"),
  );
  return { controller, state: () => state };
}

test("load sets loading, then data on success", async () => {
  const calls: string[] = [];
  const resource = makeResource(async (id) => {
    calls.push(id);
    return `usage:${id}`;
  });

  const pending = resource.controller.load("c1");
  assert.deepEqual(resource.state(), { data: null, loading: true, error: null });
  await pending;

  assert.deepEqual(calls, ["c1"]);
  assert.deepEqual(resource.state(), { data: "usage:c1", loading: false, error: null });
});

test("stale response from an earlier load is ignored", async () => {
  const first = deferred<string>();
  const second = deferred<string>();
  const pending = [first.promise, second.promise];
  const resource = makeResource(() => pending.shift()!);

  const firstLoad = resource.controller.load("c1");
  const secondLoad = resource.controller.load("c1");
  second.resolve("fresh");
  await secondLoad;
  assert.deepEqual(resource.state(), { data: "fresh", loading: false, error: null });

  first.resolve("stale");
  await firstLoad;
  assert.deepEqual(resource.state(), { data: "fresh", loading: false, error: null });
});

test("stale failure from an earlier load does not overwrite a newer result", async () => {
  const first = deferred<string>();
  const second = deferred<string>();
  const pending = [first.promise, second.promise];
  const resource = makeResource(() => pending.shift()!);

  const firstLoad = resource.controller.load("c1");
  const secondLoad = resource.controller.load("c1");
  second.resolve("fresh");
  await secondLoad;

  first.reject(new Error("stale failure"));
  await firstLoad;
  assert.deepEqual(resource.state(), { data: "fresh", loading: false, error: null });
});

test("failure records its error and keeps previous data until retry succeeds", async () => {
  const first = deferred<string>();
  const fetcher = () => first.promise;
  const resource = makeResource(fetcher, { data: "old", loading: false, error: null });

  const failedLoad = resource.controller.load("c1");
  assert.deepEqual(resource.state(), { data: "old", loading: true, error: null });
  first.reject(new Error("ledger failed"));
  await failedLoad;
  assert.deepEqual(resource.state(), {
    data: "old",
    loading: false,
    error: "ledger failed",
  });

  const retry = makeResource(async () => "retried");
  await retry.controller.load("c1");
  assert.deepEqual(retry.state(), { data: "retried", loading: false, error: null });
});

test("retry clears the previous error while loading", async () => {
  const result = deferred<string>();
  let attempt = 0;
  const resource = makeResource(() => {
    attempt += 1;
    return attempt === 1 ? Promise.reject(new Error("boom")) : result.promise;
  });

  await resource.controller.load("c1");
  assert.deepEqual(resource.state(), { data: null, loading: false, error: "boom" });

  const retryLoad = resource.controller.load("c1");
  assert.deepEqual(resource.state(), { data: null, loading: true, error: null });
  result.resolve("ok");
  await retryLoad;
  assert.deepEqual(resource.state(), { data: "ok", loading: false, error: null });
});

test("null conversation clears state without fetching", async () => {
  let fetched = false;
  const resource = makeResource(
    async () => {
      fetched = true;
      return "value";
    },
    { data: "previous", loading: true, error: "old error" },
  );

  await resource.controller.load(null);

  assert.equal(fetched, false);
  assert.deepEqual(resource.state(), { data: null, loading: false, error: null });
});

test("invalidate makes the in-flight response ignored", async () => {
  const request = deferred<string>();
  const resource = makeResource(() => request.promise);

  const load = resource.controller.load("c1");
  resource.controller.invalidate();
  request.resolve("late");
  await load;

  assert.deepEqual(resource.state(), { data: null, loading: true, error: null });
});

test("two instances keep independent state, sequences and errors", async () => {
  const usage = deferred<string>();
  const messages = deferred<string>();
  const usageResource = makeResource(() => usage.promise);
  const messagesResource = makeResource(() => messages.promise);

  const usageLoad = usageResource.controller.load("c1");
  const messagesLoad = messagesResource.controller.load("c1");
  usage.resolve("overall");
  await usageLoad;
  messages.reject(new Error("ledger failed"));
  await messagesLoad;

  assert.deepEqual(usageResource.state(), {
    data: "overall",
    loading: false,
    error: null,
  });
  assert.deepEqual(messagesResource.state(), {
    data: null,
    loading: false,
    error: "ledger failed",
  });

  const nextUsage = deferred<string>();
  const nextMessages = deferred<string>();
  const usageQueue = [nextUsage.promise];
  const messagesQueue = [nextMessages.promise];
  const independentUsage = makeResource(() => usageQueue.shift()!);
  const independentMessages = makeResource(() => messagesQueue.shift()!);

  const usageLoad2 = independentUsage.controller.load("c2");
  const messagesLoad2 = independentMessages.controller.load("c2");
  independentUsage.controller.invalidate();
  nextUsage.resolve("late overall");
  await usageLoad2;
  nextMessages.resolve("messages ok");
  await messagesLoad2;

  assert.deepEqual(independentUsage.state(), { data: null, loading: true, error: null });
  assert.deepEqual(independentMessages.state(), {
    data: "messages ok",
    loading: false,
    error: null,
  });
});
