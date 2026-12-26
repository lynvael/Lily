export interface StatsResourceState<T> {
  data: T | null;
  loading: boolean;
  error: string | null;
}

export type StatsResourceUpdate<T> = (previous: StatsResourceState<T>) => StatsResourceState<T>;
export type StatsResourceDispatch<T> = (update: StatsResourceUpdate<T>) => void;

export interface StatsResourceController {
  load(conversationId: string | null): Promise<void>;
  invalidate(): void;
}

/**
 * Latest-request-wins loader for one stats resource. Each instance owns its
 * request sequence, so stale responses and invalidation never cross resources.
 */
export function createStatsResource<T>(
  fetchForConversation: (conversationId: string) => Promise<T>,
  dispatch: StatsResourceDispatch<T>,
  formatError: (caught: unknown) => string,
): StatsResourceController {
  let requestSeq = 0;

  const load = async (conversationId: string | null): Promise<void> => {
    const seq = ++requestSeq;
    if (!conversationId) {
      dispatch(() => ({ data: null, loading: false, error: null }));
      return;
    }
    dispatch((previous) => ({ ...previous, loading: true, error: null }));
    try {
      const result = await fetchForConversation(conversationId);
      if (requestSeq !== seq) {
        return;
      }
      dispatch((previous) => ({ ...previous, data: result, loading: false }));
    } catch (caught) {
      if (requestSeq !== seq) {
        return;
      }
      dispatch((previous) => ({ ...previous, error: formatError(caught), loading: false }));
    }
  };

  const invalidate = (): void => {
    requestSeq += 1;
  };

  return { load, invalidate };
}
