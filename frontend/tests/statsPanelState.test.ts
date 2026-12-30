import { test } from "node:test";
import assert from "node:assert/strict";
import {
  STATS_OVERALL_SELECTION,
  STATS_PANEL_DEFAULT_WIDTH,
  STATS_PANEL_MAX_WIDTH,
  STATS_PANEL_MIN_CHAT_WIDTH,
  STATS_PANEL_MIN_WIDTH,
  clampStatsPanelWidth,
  useStatsPanelStore,
} from "../src/pages/chat/statsPanelState.ts";

function resetStatsPanelState(): void {
  useStatsPanelStore.setState({
    statsPanelOpen: false,
    statsPanelSelection: STATS_OVERALL_SELECTION,
    statsPanelWidth: STATS_PANEL_DEFAULT_WIDTH,
  });
}

test("stats panel width clamp keeps bounds and safe fallback", () => {
  const cases: Array<[number, number]> = [
    [0, STATS_PANEL_MIN_WIDTH],
    [-50, STATS_PANEL_MIN_WIDTH],
    [STATS_PANEL_MIN_WIDTH, STATS_PANEL_MIN_WIDTH],
    [400.6, 401],
    [STATS_PANEL_MAX_WIDTH, STATS_PANEL_MAX_WIDTH],
    [999, STATS_PANEL_MAX_WIDTH],
    [Number.NaN, STATS_PANEL_DEFAULT_WIDTH],
    [Number.POSITIVE_INFINITY, STATS_PANEL_DEFAULT_WIDTH],
  ];
  for (const [input, expected] of cases) {
    assert.equal(clampStatsPanelWidth(input), expected);
  }
  assert.equal(STATS_PANEL_MIN_CHAT_WIDTH, 360);
});

test("stats panel defaults are collapsed Overall at default width", () => {
  resetStatsPanelState();
  const state = useStatsPanelStore.getState();
  assert.equal(state.statsPanelOpen, false);
  assert.equal(state.statsPanelSelection, STATS_OVERALL_SELECTION);
  assert.equal(state.statsPanelSelection, "overall");
  assert.equal(state.statsPanelWidth, STATS_PANEL_DEFAULT_WIDTH);
});

test("stats panel opens, switches scope, resizes and closes session-only", () => {
  resetStatsPanelState();
  const store = useStatsPanelStore.getState();
  store.openStatsPanel();
  assert.equal(useStatsPanelStore.getState().statsPanelOpen, true);
  assert.equal(useStatsPanelStore.getState().statsPanelSelection, "overall");

  useStatsPanelStore.getState().openStatsPanel("llm:openai-fast:gpt-4.1-mini");
  assert.equal(useStatsPanelStore.getState().statsPanelSelection, "llm:openai-fast:gpt-4.1-mini");

  useStatsPanelStore.getState().setStatsPanelSelection("overall");
  useStatsPanelStore.getState().setStatsPanelWidth(900);
  assert.equal(useStatsPanelStore.getState().statsPanelSelection, "overall");
  assert.equal(useStatsPanelStore.getState().statsPanelWidth, STATS_PANEL_MAX_WIDTH);

  useStatsPanelStore.getState().closeStatsPanel();
  assert.equal(useStatsPanelStore.getState().statsPanelOpen, false);
  assert.equal(useStatsPanelStore.getState().statsPanelWidth, STATS_PANEL_MAX_WIDTH);

  useStatsPanelStore.getState().toggleStatsPanel();
  assert.equal(useStatsPanelStore.getState().statsPanelOpen, true);
  useStatsPanelStore.getState().toggleStatsPanel();
  assert.equal(useStatsPanelStore.getState().statsPanelOpen, false);
});

test("stats panel state never writes browser storage", () => {
  resetStatsPanelState();
  const calls: string[] = [];
  Object.defineProperty(globalThis, "window", {
    value: {
      localStorage: {
        getItem: (key: string) => {
          calls.push(`get:${key}`);
          return null;
        },
        setItem: (key: string) => {
          calls.push(`set:${key}`);
        },
      },
    },
    configurable: true,
    writable: true,
  });
  try {
    useStatsPanelStore.getState().openStatsPanel("profile");
    useStatsPanelStore.getState().setStatsPanelWidth(500);
    useStatsPanelStore.getState().setStatsPanelSelection("overall");
    useStatsPanelStore.getState().closeStatsPanel();
  } finally {
    delete (globalThis as { window?: unknown }).window;
  }
  assert.deepEqual(calls, []);
  resetStatsPanelState();
});
