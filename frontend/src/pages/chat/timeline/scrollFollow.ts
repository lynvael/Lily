export const AUTO_SCROLL_THRESHOLD = 120;

const EPSILON = 0.5;

export interface ScrollMetrics {
  top: number;
  height: number;
  viewport: number;
}

export interface LayoutSnapshot {
  firstId: string | null;
  lastId: string | null;
  loaded: boolean;
  top: number;
  height: number;
}

export interface FollowState {
  stuck: boolean;
  /** Bottom scrollTop our smooth follow is animating toward; null when idle. */
  smoothTarget: number | null;
  lastTop: number;
  lastHeight: number;
  lastMaxTop: number;
}

export interface ScrollUpdate {
  state: FollowState;
  abortSmooth: boolean;
}

export type ScrollAction =
  | { kind: "none" }
  | { kind: "jump"; top: number }
  | { kind: "smooth"; top: number };

export interface LayoutUpdate {
  action: ScrollAction;
  state: FollowState;
}

export interface ContentLayoutInput {
  previous: LayoutSnapshot | null;
  firstId: string | null;
  lastId: string | null;
  loaded: boolean;
  containsPreviousFirst: boolean;
  metrics: ScrollMetrics;
  state: FollowState;
  reduceMotion: boolean;
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(Math.max(value, min), max);
}

export function maxScrollTop(metrics: ScrollMetrics): number {
  return Math.max(0, metrics.height - metrics.viewport);
}

function bottomState(state: FollowState, metrics: ScrollMetrics, maxTop: number): FollowState {
  return {
    ...state,
    stuck: true,
    smoothTarget: null,
    lastTop: maxTop,
    lastHeight: metrics.height,
    lastMaxTop: maxTop,
  };
}

export function createFollowState(metrics: ScrollMetrics): FollowState {
  const maxTop = maxScrollTop(metrics);
  return {
    stuck: true,
    smoothTarget: null,
    lastTop: clamp(metrics.top, 0, maxTop),
    lastHeight: metrics.height,
    lastMaxTop: maxTop,
  };
}

export function planBottomJump(state: FollowState, metrics: ScrollMetrics): LayoutUpdate {
  const maxTop = maxScrollTop(metrics);
  return { action: { kind: "jump", top: maxTop }, state: bottomState(state, metrics, maxTop) };
}

export function applyScroll(
  state: FollowState,
  metrics: ScrollMetrics,
  threshold = AUTO_SCROLL_THRESHOLD,
): ScrollUpdate {
  const maxTop = maxScrollTop(metrics);
  const top = clamp(metrics.top, 0, maxTop);
  if (Math.abs(top - state.lastTop) <= EPSILON) {
    return { state, abortSmooth: false };
  }
  const movedUp = top < state.lastTop - EPSILON;
  const atBottom = maxTop - top <= EPSILON;
  const nearBottom = maxTop - top <= threshold;

  if (state.smoothTarget !== null) {
    if (atBottom || top >= state.smoothTarget - EPSILON) {
      return {
        state: { ...state, stuck: true, smoothTarget: null, lastTop: top },
        abortSmooth: false,
      };
    }
    // Intermediate animation events move down; any upward step means the user
    // grabbed the scroll position with a wheel, touch, pointer or key gesture.
    if (movedUp) {
      return {
        state: { ...state, stuck: false, smoothTarget: null, lastTop: top },
        abortSmooth: true,
      };
    }
    return { state: { ...state, lastTop: top }, abortSmooth: false };
  }

  const stuck = movedUp && top < maxTop - EPSILON ? false : nearBottom;
  return { state: { ...state, stuck, lastTop: top }, abortSmooth: false };
}

export function planGrowthFollow(
  state: FollowState,
  metrics: ScrollMetrics,
  reduceMotion: boolean,
  tailChanged = false,
): LayoutUpdate {
  const maxTop = maxScrollTop(metrics);
  const top = clamp(metrics.top, 0, maxTop);
  // A shrinking viewport raises maxTop without changing content height.
  const grew =
    metrics.height > state.lastHeight + EPSILON ||
    maxTop > state.lastMaxTop + EPSILON;
  if (state.stuck && (grew || tailChanged) && maxTop > top + EPSILON) {
    if (reduceMotion) {
      return {
        action: { kind: "jump", top: maxTop },
        state: bottomState(state, metrics, maxTop),
      };
    }
    return {
      action: { kind: "smooth", top: maxTop },
      state: {
        ...state,
        stuck: true,
        smoothTarget: maxTop,
        lastTop: top,
        lastHeight: metrics.height,
        lastMaxTop: maxTop,
      },
    };
  }
  return {
    action: { kind: "none" },
    state: {
      ...state,
      smoothTarget:
        state.smoothTarget !== null && maxTop <= top + EPSILON ? null : state.smoothTarget,
      lastTop: top,
      lastHeight: metrics.height,
      lastMaxTop: maxTop,
    },
  };
}

export function planContentLayout(input: ContentLayoutInput): LayoutUpdate {
  const {
    previous,
    firstId,
    lastId,
    loaded,
    containsPreviousFirst,
    metrics,
    state,
    reduceMotion,
  } = input;
  const maxTop = maxScrollTop(metrics);
  const top = clamp(metrics.top, 0, maxTop);

  if (previous === null) {
    return planBottomJump(state, metrics);
  }

  if (previous.firstId !== firstId) {
    if (containsPreviousFirst) {
      const target = clamp(previous.top + (metrics.height - previous.height), 0, maxTop);
      return {
        action: { kind: "jump", top: target },
        state: {
          ...state,
          smoothTarget: null,
          lastTop: target,
          lastHeight: metrics.height,
          lastMaxTop: maxTop,
        },
      };
    }
    const appendedToEmpty = previous.firstId === null && previous.loaded && loaded && firstId !== null;
    if (appendedToEmpty) {
      return planGrowthFollow(state, metrics, reduceMotion, true);
    }
    if (state.stuck) {
      return planBottomJump(state, metrics);
    }
    return {
      action: { kind: "none" },
      state: {
        ...state,
        smoothTarget: null,
        lastTop: top,
        lastHeight: metrics.height,
        lastMaxTop: maxTop,
      },
    };
  }

  const tailChanged = previous.firstId !== null && previous.lastId !== lastId;
  return planGrowthFollow(state, metrics, reduceMotion, tailChanged);
}
