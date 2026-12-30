import { test } from "node:test";
import assert from "node:assert/strict";
import {
  THEME_STORAGE_KEY,
  initialTheme,
  useAppStore,
} from "../src/app/appStore.ts";

function installWindow(localStorage: unknown): void {
  Object.defineProperty(globalThis, "window", {
    value: { localStorage },
    configurable: true,
    writable: true,
  });
}

function clearWindow(): void {
  delete (globalThis as { window?: unknown }).window;
}

function resetAppState(): void {
  useAppStore.setState({ screen: "chat", theme: "dark" });
}

test("initialTheme reads lily.theme and falls back to dark", () => {
  const keys: string[] = [];
  installWindow({
    getItem(key: string) {
      keys.push(key);
      return "light";
    },
  });
  assert.equal(initialTheme(), "light");
  assert.deepEqual(keys, ["lily.theme"]);

  installWindow({ getItem: () => "dark" });
  assert.equal(initialTheme(), "dark");
  installWindow({ getItem: () => null });
  assert.equal(initialTheme(), "dark");
  installWindow({
    getItem: () => {
      throw new Error("storage unavailable");
    },
  });
  assert.equal(initialTheme(), "dark");

  installWindow({});
  Object.defineProperty(globalThis.window, "localStorage", {
    get() {
      throw new Error("storage blocked");
    },
  });
  assert.equal(initialTheme(), "dark");
  clearWindow();
  assert.equal(THEME_STORAGE_KEY, "lily.theme");
});

test("appStore owns screen navigation", () => {
  resetAppState();
  assert.equal(useAppStore.getState().screen, "chat");
  useAppStore.getState().setScreen("settings");
  assert.equal(useAppStore.getState().screen, "settings");
  useAppStore.getState().setScreen("chat");
  assert.equal(useAppStore.getState().screen, "chat");
});

test("appStore persists theme under lily.theme and survives storage failure", () => {
  resetAppState();
  const writes: Array<[string, string]> = [];
  installWindow({
    getItem: () => null,
    setItem: (key: string, value: string) => {
      writes.push([key, value]);
    },
  });

  useAppStore.getState().setTheme("light");
  assert.equal(useAppStore.getState().theme, "light");
  assert.deepEqual(writes, [["lily.theme", "light"]]);

  installWindow({
    getItem: () => null,
    setItem: () => {
      throw new Error("quota exceeded");
    },
  });
  useAppStore.getState().setTheme("dark");
  assert.equal(useAppStore.getState().theme, "dark");
  clearWindow();
});
