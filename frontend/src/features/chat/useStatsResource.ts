import { useState } from "react";
import { errorMessage } from "../../lib/utils";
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
  fetchForConversation: (conversationId: string) => Promise<T>,
): StatsResource<T> {
  const [state, setState] = useState<StatsResourceState<T>>(() => ({
    data: null,
    loading: initiallyLoading,
    error: null,
  }));
  const [controller] = useState(() =>
    createStatsResource(fetchForConversation, setState, errorMessage),
  );

  return { ...state, load: controller.load, invalidate: controller.invalidate };
}
