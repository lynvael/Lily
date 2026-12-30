import { create } from "zustand";
import { getBackend, type MCPSnapshot } from "../../shared/api/backend";
import { errorMessage } from "../../shared/lib/utils";
import {
  MCP_PENDING,
  MCP_POLL_INTERVAL_MS,
  shouldPollMCP,
} from "./mcpState";

interface MCPState {
  snapshot: MCPSnapshot | null;
  loading: boolean;
  error: string | null;
  pending: Readonly<Record<string, boolean>>;
  load: () => Promise<void>;
  refresh: () => Promise<void>;
  /** Refreshes the snapshot through the serialized queue after a Tools switch save. */
  refreshAfterToolsChange: () => Promise<void>;
  reload: () => Promise<MCPSnapshot>;
  confirmTrust: (id: string, fingerprint: string) => Promise<MCPSnapshot>;
  reconnect: (id: string) => Promise<MCPSnapshot>;
  setServerEnabled: (id: string, enabled: boolean) => Promise<MCPSnapshot>;
  setToolEnabled: (toolID: string, enabled: boolean) => Promise<MCPSnapshot>;
}

export const useMCPStore = create<MCPState>()((set, get) => {
  // All backend snapshot calls run one at a time, so a slower poll or action
  // response can never overwrite a newer state, even while servers connect.
  let queue: Promise<void> = Promise.resolve();
  let pollTimer: ReturnType<typeof setTimeout> | null = null;
  let pollInFlight = false;
  let loadingCount = 0;
  const pendingCounts = new Map<string, number>();

  function changePending(key: string | null, delta: number): void {
    if (key === null) {
      return;
    }
    const count = (pendingCounts.get(key) ?? 0) + delta;
    if (count <= 0) {
      pendingCounts.delete(key);
    } else {
      pendingCounts.set(key, count);
    }
    set((state) => {
      const pending = { ...state.pending };
      if (count <= 0) {
        delete pending[key];
      } else {
        pending[key] = true;
      }
      return { pending };
    });
  }

  function clearPollTimer(): void {
    if (pollTimer !== null) {
      clearTimeout(pollTimer);
      pollTimer = null;
    }
  }

  function schedulePoll(): void {
    if (pollTimer !== null || pollInFlight) {
      return;
    }
    if (!shouldPollMCP(get().snapshot, get().error)) {
      return;
    }
    pollTimer = setTimeout(() => {
      pollTimer = null;
      void pollOnce();
    }, MCP_POLL_INTERVAL_MS);
  }

  function applySnapshot(snapshot: MCPSnapshot): void {
    set({ snapshot, error: null });
    clearPollTimer();
    schedulePoll();
  }

  function enqueueSnapshotCall<T extends MCPSnapshot>(
    key: string | null,
    task: () => Promise<T>,
  ): Promise<T> {
    changePending(key, 1);
    const run = queue.then(
      () => task(),
      () => task(),
    );
    queue = run.then(
      () => undefined,
      () => undefined,
    );
    return run.then(
      (snapshot) => {
        changePending(key, -1);
        applySnapshot(snapshot);
        return snapshot;
      },
      (error) => {
        changePending(key, -1);
        throw error;
      },
    );
  }

  async function pollOnce(): Promise<void> {
    if (pollInFlight || !shouldPollMCP(get().snapshot, get().error)) {
      return;
    }
    pollInFlight = true;
    try {
      await enqueueSnapshotCall(null, () => getBackend().getMCPServers());
    } catch (error) {
      set({ error: errorMessage(error) });
    } finally {
      pollInFlight = false;
    }
    if (shouldPollMCP(get().snapshot, get().error)) {
      schedulePoll();
    }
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

  async function refreshSnapshot(): Promise<void> {
    clearPollTimer();
    beginLoading();
    set({ error: null });
    try {
      await enqueueSnapshotCall(null, () => getBackend().getMCPServers());
    } catch (error) {
      set({ error: errorMessage(error) });
    } finally {
      endLoading();
    }
  }

  async function refresh(): Promise<void> {
    if (get().loading) {
      return;
    }
    await refreshSnapshot();
  }

  return {
    snapshot: null,
    loading: false,
    error: null,
    pending: {},

    load: async () => {
      if (get().snapshot || get().loading) {
        return;
      }
      await refresh();
    },

    refresh,

    refreshAfterToolsChange: refreshSnapshot,

    reload: () => enqueueSnapshotCall(MCP_PENDING.reload, () => getBackend().reloadMCP()),

    confirmTrust: (id, fingerprint) =>
      enqueueSnapshotCall(MCP_PENDING.trust(id), () =>
        getBackend().confirmMCPTrust(id, fingerprint),
      ),

    reconnect: (id) =>
      enqueueSnapshotCall(MCP_PENDING.reconnect(id), () => getBackend().reconnectMCP(id)),

    setServerEnabled: (id, enabled) =>
      enqueueSnapshotCall(MCP_PENDING.server(id), () =>
        getBackend().setMCPServerEnabled(id, enabled),
      ),

    setToolEnabled: (toolID, enabled) =>
      enqueueSnapshotCall(MCP_PENDING.tool(toolID), () =>
        getBackend().setMCPToolEnabled(toolID, enabled),
      ),
  };
});
