import { test } from "node:test";
import assert from "node:assert/strict";
import {
  applyScroll,
  createFollowState,
  planBottomJump,
  planContentLayout,
  planGrowthFollow,
  type ContentLayoutInput,
  type FollowState,
  type ScrollMetrics,
} from "../src/pages/chat/timeline/scrollFollow.ts";

function metrics(top: number, height: number, viewport = 500): ScrollMetrics {
  return { top, height, viewport };
}

function followState(overrides: Partial<FollowState> = {}): FollowState {
  const lastHeight = overrides.lastHeight ?? 0;
  return {
    stuck: true,
    smoothTarget: null,
    lastTop: 0,
    lastHeight,
    lastMaxTop: Math.max(0, lastHeight - 500),
    ...overrides,
  };
}

function layoutInput(overrides: Partial<ContentLayoutInput> = {}): ContentLayoutInput {
  const previous = {
    firstId: "m1",
    lastId: "m2",
    loaded: true,
    top: 900,
    height: 2000,
  };
  const current = metrics(900, 2000);
  return {
    previous,
    firstId: "m1",
    lastId: "m2",
    loaded: true,
    containsPreviousFirst: true,
    metrics: current,
    state: createFollowState(current),
    reduceMotion: false,
    ...overrides,
  };
}

test("createFollowState starts stuck at the clamped current position", () => {
  const state = createFollowState(metrics(900, 2000, 500));
  assert.deepEqual(state, {
    stuck: true,
    smoothTarget: null,
    lastTop: 900,
    lastHeight: 2000,
    lastMaxTop: 1500,
  });
  const clamped = createFollowState(metrics(4000, 2000, 500));
  assert.equal(clamped.lastTop, 1500);
  assert.equal(clamped.lastMaxTop, 1500);
});

const scrollCases: Array<{
  name: string;
  state: FollowState;
  metrics: ScrollMetrics;
  expected: Partial<FollowState>;
  abortSmooth?: boolean;
}> = [
  {
    name: "scrolling up away from the bottom unsticks",
    state: followState({ lastTop: 1500, lastHeight: 2000 }),
    metrics: metrics(900, 2000),
    expected: { stuck: false, lastTop: 900 },
  },
  {
    name: "an upward step unsticks even within the bottom threshold",
    state: followState({ lastTop: 1500, lastHeight: 2000 }),
    metrics: metrics(1400, 2000),
    expected: { stuck: false, lastTop: 1400 },
  },
  {
    name: "scrolling down into the bottom threshold resticks",
    state: followState({ stuck: false, lastTop: 900, lastHeight: 2000 }),
    metrics: metrics(1400, 2000),
    expected: { stuck: true, lastTop: 1400 },
  },
  {
    name: "scrolling down beyond the threshold stays unstuck",
    state: followState({ stuck: false, lastTop: 900, lastHeight: 2000 }),
    metrics: metrics(1379, 2000),
    expected: { stuck: false, lastTop: 1379 },
  },
  {
    name: "scrolling down to exactly the threshold boundary sticks",
    state: followState({ stuck: false, lastTop: 900, lastHeight: 2000 }),
    metrics: metrics(1380, 2000),
    expected: { stuck: true, lastTop: 1380 },
  },
  {
    name: "content shrinking and clamping the scroller keeps it stuck",
    state: followState({ lastTop: 1500, lastHeight: 2000 }),
    metrics: metrics(1200, 1700),
    expected: { stuck: true, lastTop: 1200 },
  },
  {
    name: "smooth follow intermediate events keep stuck",
    state: followState({ smoothTarget: 1500, lastTop: 1200, lastHeight: 2000 }),
    metrics: metrics(1300, 2000),
    expected: { stuck: true, smoothTarget: 1500, lastTop: 1300 },
  },
  {
    name: "smooth follow reaching the target sticks at the bottom",
    state: followState({ smoothTarget: 1500, lastTop: 1300, lastHeight: 2000 }),
    metrics: metrics(1500, 2000),
    expected: { stuck: true, smoothTarget: null, lastTop: 1500 },
  },
  {
    name: "shrink clamping during smooth follow finishes at the new bottom",
    state: followState({ smoothTarget: 1500, lastTop: 1300, lastHeight: 2000 }),
    metrics: metrics(1200, 1700),
    expected: { stuck: true, smoothTarget: null, lastTop: 1200 },
  },
  {
    name: "upward gesture interrupts smooth follow even within the threshold",
    state: followState({ smoothTarget: 1500, lastTop: 1480, lastHeight: 2000 }),
    metrics: metrics(1420, 2000),
    expected: { stuck: false, smoothTarget: null, lastTop: 1420 },
    abortSmooth: true,
  },
  {
    name: "a sub-pixel scroll delta is ignored",
    state: followState({ lastTop: 900, lastHeight: 2000 }),
    metrics: metrics(900.2, 2000),
    expected: { lastTop: 900 },
  },
];

for (const scenario of scrollCases) {
  test(`applyScroll: ${scenario.name}`, () => {
    const result = applyScroll(scenario.state, scenario.metrics);
    assert.deepEqual(result.state, { ...scenario.state, ...scenario.expected });
    assert.equal(result.abortSmooth, scenario.abortSmooth ?? false);
  });
}

test("applyScroll leaves the state untouched when the position did not change", () => {
  const state = followState({ lastTop: 900, lastHeight: 2000 });
  const result = applyScroll(state, metrics(900, 2000));
  assert.equal(result.state, state);
  assert.equal(result.abortSmooth, false);
});

const growthCases: Array<{
  name: string;
  state: FollowState;
  metrics: ScrollMetrics;
  reduceMotion?: boolean;
  tailChanged?: boolean;
  action: { kind: "none" } | { kind: "jump" | "smooth"; top: number };
  expected: Partial<FollowState>;
}> = [
  {
    name: "growth while stuck smoothly follows a new bottom",
    state: followState({ lastTop: 1500, lastHeight: 2000 }),
    metrics: metrics(1500, 2050),
    action: { kind: "smooth", top: 1550 },
    expected: {
      stuck: true,
      smoothTarget: 1550,
      lastTop: 1500,
      lastHeight: 2050,
      lastMaxTop: 1550,
    },
  },
  {
    name: "reduced motion jumps to the new bottom",
    state: followState({ lastTop: 1500, lastHeight: 2000 }),
    metrics: metrics(1500, 2050),
    reduceMotion: true,
    action: { kind: "jump", top: 1550 },
    expected: {
      stuck: true,
      smoothTarget: null,
      lastTop: 1550,
      lastHeight: 2050,
      lastMaxTop: 1550,
    },
  },
  {
    name: "appended tail follows even without net height growth",
    state: followState({ lastTop: 1420, lastHeight: 2000 }),
    metrics: metrics(1420, 1980),
    tailChanged: true,
    action: { kind: "smooth", top: 1480 },
    expected: {
      stuck: true,
      smoothTarget: 1480,
      lastTop: 1420,
      lastHeight: 1980,
      lastMaxTop: 1480,
    },
  },
  {
    name: "growth while unstuck does not move the viewport",
    state: followState({ stuck: false, lastTop: 900, lastHeight: 2000 }),
    metrics: metrics(900, 2050),
    action: { kind: "none" },
    expected: {
      stuck: false,
      smoothTarget: null,
      lastTop: 900,
      lastHeight: 2050,
      lastMaxTop: 1550,
    },
  },
  {
    name: "no growth keeps stuck and only records the baseline",
    state: followState({ lastTop: 1400, lastHeight: 2000 }),
    metrics: metrics(1400, 2000),
    action: { kind: "none" },
    expected: {
      stuck: true,
      smoothTarget: null,
      lastTop: 1400,
      lastHeight: 2000,
      lastMaxTop: 1500,
    },
  },
  {
    name: "growth that still fits the viewport needs no scroll",
    state: followState({ lastTop: 0, lastHeight: 400 }),
    metrics: metrics(0, 450),
    action: { kind: "none" },
    expected: { stuck: true, lastTop: 0, lastHeight: 450, lastMaxTop: 0 },
  },
  {
    name: "growth during a smooth follow retargets the animation",
    state: followState({ smoothTarget: 1550, lastTop: 1520, lastHeight: 2050 }),
    metrics: metrics(1520, 2100),
    action: { kind: "smooth", top: 1600 },
    expected: {
      stuck: true,
      smoothTarget: 1600,
      lastTop: 1520,
      lastHeight: 2100,
      lastMaxTop: 1600,
    },
  },
  {
    name: "viewport shrink while stuck smoothly follows the new bottom",
    state: followState({ lastTop: 1500, lastHeight: 2000 }),
    metrics: metrics(1500, 2000, 400),
    action: { kind: "smooth", top: 1600 },
    expected: {
      stuck: true,
      smoothTarget: 1600,
      lastTop: 1500,
      lastHeight: 2000,
      lastMaxTop: 1600,
    },
  },
  {
    name: "viewport shrink while unstuck does not move the viewport",
    state: followState({ stuck: false, lastTop: 900, lastHeight: 2000 }),
    metrics: metrics(900, 2000, 400),
    action: { kind: "none" },
    expected: {
      stuck: false,
      smoothTarget: null,
      lastTop: 900,
      lastHeight: 2000,
      lastMaxTop: 1600,
    },
  },
  {
    name: "viewport shrink with reduced motion jumps to the new bottom",
    state: followState({ lastTop: 1500, lastHeight: 2000 }),
    metrics: metrics(1500, 2000, 400),
    reduceMotion: true,
    action: { kind: "jump", top: 1600 },
    expected: {
      stuck: true,
      smoothTarget: null,
      lastTop: 1600,
      lastHeight: 2000,
      lastMaxTop: 1600,
    },
  },
  {
    name: "shrink to the current position clears a stale smooth target",
    state: followState({ smoothTarget: 1600, lastTop: 1500, lastHeight: 2100 }),
    metrics: metrics(1500, 2000, 500),
    action: { kind: "none" },
    expected: {
      stuck: true,
      smoothTarget: null,
      lastTop: 1500,
      lastHeight: 2000,
      lastMaxTop: 1500,
    },
  },
  {
    name: "shrink below the current position clears a stale smooth target",
    state: followState({ smoothTarget: 1600, lastTop: 1550, lastHeight: 2100 }),
    metrics: metrics(1550, 1700, 500),
    action: { kind: "none" },
    expected: {
      stuck: true,
      smoothTarget: null,
      lastTop: 1200,
      lastHeight: 1700,
      lastMaxTop: 1200,
    },
  },
];

for (const scenario of growthCases) {
  test(`planGrowthFollow: ${scenario.name}`, () => {
    const plan = planGrowthFollow(
      scenario.state,
      scenario.metrics,
      scenario.reduceMotion ?? false,
      scenario.tailChanged ?? false,
    );
    assert.deepEqual(plan.action, scenario.action);
    assert.deepEqual(plan.state, { ...scenario.state, ...scenario.expected });
  });
}

test("user scroll away pauses following until scrolling back to the bottom", () => {
  let state = createFollowState(metrics(1500, 2000, 500));
  state = applyScroll(state, metrics(900, 2000, 500)).state;
  assert.equal(state.stuck, false);

  const paused = planGrowthFollow(state, metrics(900, 2100, 500), false);
  assert.deepEqual(paused.action, { kind: "none" });
  state = paused.state;

  state = applyScroll(state, metrics(1600, 2100, 500)).state;
  assert.equal(state.stuck, true);

  const resumed = planGrowthFollow(state, metrics(1600, 2200, 500), false);
  assert.deepEqual(resumed.action, { kind: "smooth", top: 1700 });
});

test("aborting an in-flight smooth follow and scrolling back down re-attaches", () => {
  let state = createFollowState(metrics(1500, 2000, 500));

  const grew = planGrowthFollow(state, metrics(1500, 2050, 500), false);
  assert.deepEqual(grew.action, { kind: "smooth", top: 1550 });
  state = grew.state;

  const progress = applyScroll(state, metrics(1520, 2050, 500));
  assert.equal(progress.abortSmooth, false);
  assert.equal(progress.state.smoothTarget, 1550);
  state = progress.state;

  const interrupted = applyScroll(state, metrics(1450, 2050, 500));
  assert.equal(interrupted.abortSmooth, true);
  assert.equal(interrupted.state.stuck, false);
  assert.equal(interrupted.state.smoothTarget, null);
  state = interrupted.state;

  const reattached = applyScroll(state, metrics(1550, 2050, 500));
  assert.equal(reattached.abortSmooth, false);
  assert.equal(reattached.state.stuck, true);
  state = reattached.state;

  const nextGrowth = planGrowthFollow(state, metrics(1550, 2100, 500), false);
  assert.deepEqual(nextGrowth.action, { kind: "smooth", top: 1600 });
});

test("planBottomJump lands at the bottom regardless of prior state", () => {
  const state = followState({
    stuck: false,
    smoothTarget: 1700,
    lastTop: 300,
    lastHeight: 2000,
  });
  const plan = planBottomJump(state, metrics(300, 3000, 500));
  assert.deepEqual(plan.action, { kind: "jump", top: 2500 });
  assert.deepEqual(plan.state, {
    stuck: true,
    smoothTarget: null,
    lastTop: 2500,
    lastHeight: 3000,
    lastMaxTop: 2500,
  });
});

const layoutCases: Array<{
  name: string;
  input: ContentLayoutInput;
  action: { kind: "none" } | { kind: "jump" | "smooth"; top: number };
  expected: Partial<FollowState>;
}> = [
  {
    name: "first layout jumps to the bottom instead of animating",
    input: layoutInput({
      previous: null,
      firstId: "m1",
      lastId: "m2",
      loaded: true,
      metrics: metrics(0, 2000),
      state: followState({ lastTop: 0, lastHeight: 0 }),
    }),
    action: { kind: "jump", top: 1500 },
    expected: {
      stuck: true,
      smoothTarget: null,
      lastTop: 1500,
      lastHeight: 2000,
      lastMaxTop: 1500,
    },
  },
  {
    name: "prepending older pages preserves the reading anchor",
    input: layoutInput({
      previous: { firstId: "m1", lastId: "m2", loaded: true, top: 300, height: 2000 },
      firstId: "m0",
      lastId: "m2",
      containsPreviousFirst: true,
      metrics: metrics(300, 2600),
      state: followState({ stuck: false, lastTop: 300, lastHeight: 2000 }),
    }),
    action: { kind: "jump", top: 900 },
    expected: {
      stuck: false,
      smoothTarget: null,
      lastTop: 900,
      lastHeight: 2600,
      lastMaxTop: 2100,
    },
  },
  {
    name: "prepending older pages clamps the anchor to the new maximum",
    input: layoutInput({
      previous: { firstId: "m1", lastId: "m2", loaded: true, top: 1500, height: 2000 },
      firstId: "m0",
      lastId: "m2",
      containsPreviousFirst: true,
      metrics: metrics(1500, 2100),
      state: followState({ lastTop: 1500, lastHeight: 2000 }),
    }),
    action: { kind: "jump", top: 1600 },
    expected: {
      stuck: true,
      smoothTarget: null,
      lastTop: 1600,
      lastHeight: 2100,
      lastMaxTop: 1600,
    },
  },
  {
    name: "full history replace while stuck snaps to the bottom instantly",
    input: layoutInput({
      firstId: "m5",
      lastId: "m6",
      containsPreviousFirst: false,
      metrics: metrics(900, 3000),
      state: followState({ stuck: true, lastTop: 900, lastHeight: 2000 }),
    }),
    action: { kind: "jump", top: 2500 },
    expected: {
      stuck: true,
      smoothTarget: null,
      lastTop: 2500,
      lastHeight: 3000,
      lastMaxTop: 2500,
    },
  },
  {
    name: "full history replace while unstuck leaves the viewport alone",
    input: layoutInput({
      firstId: "m5",
      lastId: "m6",
      containsPreviousFirst: false,
      metrics: metrics(900, 3000),
      state: followState({ stuck: false, lastTop: 900, lastHeight: 2000 }),
    }),
    action: { kind: "none" },
    expected: {
      stuck: false,
      smoothTarget: null,
      lastTop: 900,
      lastHeight: 3000,
      lastMaxTop: 2500,
    },
  },
  {
    name: "initial seed from the loading state snaps instantly",
    input: layoutInput({
      previous: { firstId: null, lastId: null, loaded: false, top: 0, height: 200 },
      firstId: "m1",
      lastId: "m3",
      loaded: true,
      containsPreviousFirst: false,
      metrics: metrics(0, 2000),
      state: followState({ lastTop: 0, lastHeight: 200 }),
    }),
    action: { kind: "jump", top: 1500 },
    expected: {
      stuck: true,
      smoothTarget: null,
      lastTop: 1500,
      lastHeight: 2000,
      lastMaxTop: 1500,
    },
  },
  {
    name: "first message in an empty loaded conversation follows smoothly",
    input: layoutInput({
      previous: { firstId: null, lastId: null, loaded: true, top: 0, height: 500 },
      firstId: "m1",
      lastId: "m1",
      loaded: true,
      containsPreviousFirst: false,
      metrics: metrics(0, 600),
      state: followState({ lastTop: 0, lastHeight: 500 }),
    }),
    action: { kind: "smooth", top: 100 },
    expected: {
      stuck: true,
      smoothTarget: 100,
      lastTop: 0,
      lastHeight: 600,
      lastMaxTop: 100,
    },
  },
  {
    name: "same-first growth while stuck follows smoothly",
    input: layoutInput({
      previous: { firstId: "m1", lastId: "m2", loaded: true, top: 1500, height: 2000 },
      metrics: metrics(1500, 2060),
      state: followState({ lastTop: 1500, lastHeight: 2000 }),
    }),
    action: { kind: "smooth", top: 1560 },
    expected: {
      stuck: true,
      smoothTarget: 1560,
      lastTop: 1500,
      lastHeight: 2060,
      lastMaxTop: 1560,
    },
  },
  {
    name: "same-first tail append follows even when the net height shrinks",
    input: layoutInput({
      previous: { firstId: "m1", lastId: "m2", loaded: true, top: 1420, height: 2000 },
      lastId: "m3",
      metrics: metrics(1420, 1980),
      state: followState({ lastTop: 1420, lastHeight: 2000 }),
    }),
    action: { kind: "smooth", top: 1480 },
    expected: {
      stuck: true,
      smoothTarget: 1480,
      lastTop: 1420,
      lastHeight: 1980,
      lastMaxTop: 1480,
    },
  },
  {
    name: "same-first update while unstuck does not move the viewport",
    input: layoutInput({
      metrics: metrics(900, 2060),
      state: followState({ stuck: false, lastTop: 900, lastHeight: 2000 }),
    }),
    action: { kind: "none" },
    expected: {
      stuck: false,
      smoothTarget: null,
      lastTop: 900,
      lastHeight: 2060,
      lastMaxTop: 1560,
    },
  },
];

for (const scenario of layoutCases) {
  test(`planContentLayout: ${scenario.name}`, () => {
    const plan = planContentLayout(scenario.input);
    assert.deepEqual(plan.action, scenario.action);
    assert.deepEqual(plan.state, { ...scenario.input.state, ...scenario.expected });
  });
}

test("planContentLayout honors reduced motion for incremental growth", () => {
  const plan = planContentLayout(
    layoutInput({
      previous: { firstId: "m1", lastId: "m2", loaded: true, top: 1500, height: 2000 },
      metrics: metrics(1500, 2060),
      state: followState({ lastTop: 1500, lastHeight: 2000 }),
      reduceMotion: true,
    }),
  );
  assert.deepEqual(plan.action, { kind: "jump", top: 1560 });
  assert.equal(plan.state.smoothTarget, null);
});

test("planContentLayout leaves the anchor alone when loading older pages at the top", () => {
  const plan = planContentLayout(
    layoutInput({
      previous: { firstId: "m1", lastId: "m2", loaded: true, top: 0, height: 2000 },
      firstId: "m0",
      lastId: "m2",
      containsPreviousFirst: true,
      metrics: metrics(0, 3000),
      state: followState({ stuck: false, lastTop: 0, lastHeight: 2000 }),
    }),
  );
  assert.deepEqual(plan.action, { kind: "jump", top: 1000 });
});
