import { create } from "zustand";
import type { Backend } from "../../shared/api/backend.ts";
import { errorMessage } from "../../shared/lib/utils.ts";

export type ToolsBackend = Pick<Backend, "getToolsEnabled" | "setToolsEnabled">;

export interface ToolsState {
  /** Last committed value; null until a successful load (fail closed). */
  enabled: boolean | null;
  loading: boolean;
  pending: boolean;
  error: string | null;
  saveError: string | null;
  load: () => Promise<void>;
  refresh: () => Promise<void>;
  setEnabled: (enabled: boolean) => Promise<boolean>;
  dismissSaveError: () => void;
}

export function createToolsStore(backend: () => ToolsBackend) {
  return create<ToolsState>()((set, get) => {
    let queue: Promise<void> = Promise.resolve();
    let loadingCount = 0;
    let pendingCount = 0;

    function enqueue<T>(task: () => Promise<T>): Promise<T> {
      const run = queue.then(
        () => task(),
        () => task(),
      );
      queue = run.then(
        () => undefined,
        () => undefined,
      );
      return run;
    }

    function beginLoading(): void {
      loadingCount += 1;
      set({ loading: true });
    }

    function endLoading(): void {
      loadingCount -= 1;
      if (loadingCount <= 0) {
        loadingCount = 0;
        set({ loading: false });
      }
    }

    function beginPending(): void {
      pendingCount += 1;
      set({ pending: true });
    }

    function endPending(): void {
      pendingCount -= 1;
      if (pendingCount <= 0) {
        pendingCount = 0;
        set({ pending: false });
      }
    }

    async function refresh(): Promise<void> {
      beginLoading();
      set({ error: null });
      try {
        const enabled = await enqueue(() => backend().getToolsEnabled());
        set({ enabled });
      } catch (error) {
        set({ error: errorMessage(error) });
      } finally {
        endLoading();
      }
    }

    return {
      enabled: null,
      loading: false,
      pending: false,
      error: null,
      saveError: null,

      load: async () => {
        if (get().enabled !== null || loadingCount > 0) {
          return;
        }
        await refresh();
      },

      refresh,

      setEnabled: async (enabled) => {
        if (get().enabled === null) {
          throw new Error("tool settings are not loaded");
        }
        beginPending();
        set({ saveError: null });
        try {
          const committed = await enqueue(() => backend().setToolsEnabled(enabled));
          set({ enabled: committed, error: null, saveError: null });
          return committed;
        } catch (error) {
          set({ saveError: errorMessage(error) });
          throw error;
        } finally {
          endPending();
        }
      },

      dismissSaveError: () => set({ saveError: null }),
    };
  });
}
