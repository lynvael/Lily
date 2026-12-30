import { test } from "node:test";
import assert from "node:assert/strict";
import {
  createStatsResource,
  type StatsResourceState,
} from "../src/pages/chat/statistics/statsResource.ts";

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
  fetcher: () => Promise<T>,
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
  let calls = 0;
  const resource = makeResource(async () => {
    calls += 1;
    return "usage";
  });

  const pending = resource.controller.load();
  assert.deepEqual(resource.state(), { data: null, loading: true, error: null });
  await pending;

  assert.equal(calls, 1);
  assert.deepEqual(resource.state(), { data: "usage", loading: false, error: null });
});

test("stale response from an earlier load is ignored", async () => {
  const first = deferred<string>();
  const second = deferred<string>();
  const pending = [first.promise, second.promise];
  const resource = makeResource(() => pending.shift()!);

  const firstLoad = resource.controller.load();
  const secondLoad = resource.controller.load();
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

  const firstLoad = resource.controller.load();
  const secondLoad = resource.controller.load();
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

  const failedLoad = resource.controller.load();
  assert.deepEqual(resource.state(), { data: "old", loading: true, error: null });
  first.reject(new Error("ledger failed"));
  await failedLoad;
  assert.deepEqual(resource.state(), {
    data: "old",
    loading: false,
    error: "ledger failed",
  });

  const retry = makeResource(async () => "retried");
  await retry.controller.load();
  assert.deepEqual(retry.state(), { data: "retried", loading: false, error: null });
});

test("retry clears the previous error while loading", async () => {
  const result = deferred<string>();
  let attempt = 0;
  const resource = makeResource(() => {
    attempt += 1;
    return attempt === 1 ? Promise.reject(new Error("boom")) : result.promise;
  });

  await resource.controller.load();
  assert.deepEqual(resource.state(), { data: null, loading: false, error: "boom" });

  const retryLoad = resource.controller.load();
  assert.deepEqual(resource.state(), { data: null, loading: true, error: null });
  result.resolve("ok");
  await retryLoad;
  assert.deepEqual(resource.state(), { data: "ok", loading: false, error: null });
});

test("invalidate makes the in-flight response ignored", async () => {
  const request = deferred<string>();
  const resource = makeResource(() => request.promise);

  const load = resource.controller.load();
  resource.controller.invalidate();
  request.resolve("late");
  await load;
  assert.deepEqual(resource.state(), { data: null, loading: true, error: null });
});
