import { test } from "node:test";
import assert from "node:assert/strict";
import {
  createToolsStore,
  type ToolsBackend,
} from "../src/entities/tools/toolsStoreCore.ts";

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function flush(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

class FakeToolsBackend implements ToolsBackend {
  getCalls = 0;
  setCalls: boolean[] = [];
  onGet: () => Promise<boolean> = () => Promise.resolve(true);
  onSet: (enabled: boolean) => Promise<boolean> = (enabled) => Promise.resolve(enabled);

  getToolsEnabled(): Promise<boolean> {
    this.getCalls += 1;
    return this.onGet();
  }

  setToolsEnabled(enabled: boolean): Promise<boolean> {
    this.setCalls.push(enabled);
    return this.onSet(enabled);
  }
}

test("tools store fails closed until loaded and stores the committed value", async () => {
  const backend = new FakeToolsBackend();
  const pending = deferred<boolean>();
  backend.onGet = () => pending.promise;
  const store = createToolsStore(() => backend);

  assert.equal(store.getState().enabled, null);
  await assert.rejects(() => store.getState().setEnabled(false), /not loaded/);
  assert.deepEqual(backend.setCalls, []);

  const load = store.getState().load();
  assert.equal(store.getState().loading, true);
  assert.equal(store.getState().enabled, null);

  pending.resolve(true);
  await load;
  assert.equal(store.getState().enabled, true);
  assert.equal(store.getState().loading, false);
  assert.equal(store.getState().error, null);
});

test("tools load failure stays fail closed and retry clears the error", async () => {
  const backend = new FakeToolsBackend();
  backend.onGet = () => Promise.reject(new Error("tools unavailable"));
  const store = createToolsStore(() => backend);

  await store.getState().load();
  assert.equal(store.getState().enabled, null);
  assert.equal(store.getState().loading, false);
  assert.equal(store.getState().error, "tools unavailable");
  await assert.rejects(() => store.getState().setEnabled(true), /not loaded/);
  assert.deepEqual(backend.setCalls, []);

  backend.onGet = () => Promise.resolve(false);
  await store.getState().refresh();
  assert.equal(store.getState().enabled, false);
  assert.equal(store.getState().error, null);
});

test("tools toggle returns the committed bool and keeps the previous value on failure", async () => {
  const backend = new FakeToolsBackend();
  backend.onGet = () => Promise.resolve(true);
  const store = createToolsStore(() => backend);
  await store.getState().load();

  backend.onSet = (enabled) => Promise.resolve(!enabled);
  const committed = await store.getState().setEnabled(false);
  assert.equal(committed, true);
  assert.equal(store.getState().enabled, true);
  assert.equal(store.getState().pending, false);

  backend.onSet = () => Promise.reject(new Error("save failed"));
  await assert.rejects(() => store.getState().setEnabled(false), /save failed/);
  assert.equal(store.getState().enabled, true);
  assert.equal(store.getState().saveError, "save failed");
  assert.equal(store.getState().pending, false);
  store.getState().dismissSaveError();
  assert.equal(store.getState().saveError, null);
});

test("tools refresh and toggle serialize so an older load cannot overwrite a newer commit", async () => {
  const backend = new FakeToolsBackend();
  backend.onGet = () => Promise.resolve(true);
  const store = createToolsStore(() => backend);
  await store.getState().load();

  const staleGet = deferred<boolean>();
  backend.onGet = () => staleGet.promise;
  const refresh = store.getState().refresh();

  const setResult = deferred<boolean>();
  backend.onSet = () => setResult.promise;
  const toggle = store.getState().setEnabled(false);
  assert.equal(store.getState().loading, true);
  assert.equal(store.getState().pending, true);

  staleGet.resolve(true);
  await refresh;
  assert.equal(store.getState().enabled, true);
  assert.equal(store.getState().loading, false);
  assert.equal(store.getState().pending, true);

  setResult.resolve(false);
  assert.equal(await toggle, false);
  assert.equal(store.getState().enabled, false);
  assert.equal(store.getState().pending, false);
});

test("rapid tools toggles serialize and keep the latest committed value", async () => {
  const backend = new FakeToolsBackend();
  backend.onGet = () => Promise.resolve(true);
  const store = createToolsStore(() => backend);
  await store.getState().load();

  const first = deferred<boolean>();
  const second = deferred<boolean>();
  const results = [first.promise, second.promise];
  backend.onSet = () => results.shift() ?? Promise.reject(new Error("unexpected set"));
  const firstToggle = store.getState().setEnabled(false);
  const secondToggle = store.getState().setEnabled(true);
  await flush();
  assert.deepEqual(backend.setCalls, [false]);
  assert.equal(store.getState().pending, true);

  first.resolve(false);
  assert.equal(await firstToggle, false);
  assert.equal(store.getState().enabled, false);
  assert.equal(store.getState().pending, true);
  await flush();
  assert.deepEqual(backend.setCalls, [false, true]);

  second.resolve(true);
  assert.equal(await secondToggle, true);
  assert.equal(store.getState().enabled, true);
  assert.equal(store.getState().pending, false);
});

test("tools refresh failure after load keeps the last committed value", async () => {
  const backend = new FakeToolsBackend();
  backend.onGet = () => Promise.resolve(true);
  const store = createToolsStore(() => backend);
  await store.getState().load();

  backend.onGet = () => Promise.reject(new Error("refresh failed"));
  await store.getState().refresh();
  assert.equal(store.getState().enabled, true);
  assert.equal(store.getState().error, "refresh failed");
  assert.equal(store.getState().loading, false);
});
