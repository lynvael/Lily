export interface StatsResourceState<T> {
  data: T | null;
  loading: boolean;
  error: string | null;
}

export type StatsResourceUpdate<T> = (previous: StatsResourceState<T>) => StatsResourceState<T>;
export type StatsResourceDispatch<T> = (update: StatsResourceUpdate<T>) => void;

export interface StatsResourceController {
  load(): Promise<void>;
  invalidate(): void;
}

/**
 * Latest-request-wins loader for one stats resource. Each instance owns its
 * request sequence, so stale responses and invalidation never cross resources.
 */
export function createStatsResource<T>(
  fetch: () => Promise<T>,
  dispatch: StatsResourceDispatch<T>,
  formatError: (caught: unknown) => string,
): StatsResourceController {
  let requestSeq = 0;

  const load = async (): Promise<void> => {
    const seq = ++requestSeq;
    dispatch((previous) => ({ ...previous, loading: true, error: null }));
    try {
      const result = await fetch();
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
