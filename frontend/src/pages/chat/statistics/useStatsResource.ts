import { useState } from "react";
import { errorMessage } from "../../../shared/lib/utils";
import {
  createStatsResource,
  type StatsResourceController,
  type StatsResourceState,
} from "./statsResource";

export interface StatsResource<T> extends StatsResourceState<T> {
  load: StatsResourceController["load"];
  invalidate: StatsResourceController["invalidate"];
}

/** React binding for `createStatsResource`; call once per independent resource. */
export function useStatsResource<T>(
  initiallyLoading: boolean,
  fetch: () => Promise<T>,
): StatsResource<T> {
  const [state, setState] = useState<StatsResourceState<T>>(() => ({
    data: null,
    loading: initiallyLoading,
    error: null,
  }));
  const [controller] = useState(() =>
    createStatsResource(fetch, setState, errorMessage),
  );

  return { ...state, load: controller.load, invalidate: controller.invalidate };
}
