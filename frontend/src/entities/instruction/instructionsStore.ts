import { create } from "zustand";
import { getBackend, type SystemInstruction } from "../../shared/api/backend";
import { errorMessage } from "../../shared/lib/utils";
import { moveInstructionOrder } from "./instructionsState";

interface InstructionsState {
  instructions: SystemInstruction[] | null;
  loading: boolean;
  error: string | null;
  mutating: boolean;
  load: () => Promise<void>;
  refresh: () => Promise<void>;
  create: (name: string, content: string, enabled: boolean) => Promise<void>;
  update: (id: string, name: string, content: string, enabled: boolean) => Promise<void>;
  remove: (id: string) => Promise<void>;
  setEnabled: (id: string, enabled: boolean) => Promise<void>;
  move: (id: string, direction: "up" | "down") => Promise<void>;
}

export const useInstructionsStore = create<InstructionsState>()((set, get) => {
  let queue: Promise<void> = Promise.resolve();
  let mutationCount = 0;

  function enqueueMutation<T>(task: () => Promise<T>): Promise<T> {
    mutationCount += 1;
    set({ mutating: true });
    const run = queue.then(
      () => task(),
      () => task(),
    );
    queue = run.then(
      () => undefined,
      () => undefined,
    );
    return run.finally(() => {
      mutationCount -= 1;
      if (mutationCount === 0) {
        set({ mutating: false });
      }
    });
  }

  async function refresh(): Promise<void> {
    if (get().loading) {
      return;
    }
    set({ loading: true, error: null });
    try {
      const instructions = await getBackend().getInstructions();
      set({ instructions });
    } catch (error) {
      set({ error: errorMessage(error) });
    } finally {
      set({ loading: false });
    }
  }

  function applyList(instructions: SystemInstruction[]): void {
    set({ instructions });
  }

  return {
    instructions: null,
    loading: false,
    error: null,
    mutating: false,

    load: async () => {
      if (get().instructions !== null || get().loading) {
        return;
      }
      await refresh();
    },

    refresh,

    create: async (name, content, enabled) => {
      const instructions = await enqueueMutation(() =>
        getBackend().createInstruction(name, content, enabled),
      );
      applyList(instructions);
    },

    update: async (id, name, content, enabled) => {
      const instructions = await enqueueMutation(() =>
        getBackend().updateInstruction(id, name, content, enabled),
      );
      applyList(instructions);
    },

    remove: async (id) => {
      const instructions = await enqueueMutation(() => getBackend().deleteInstruction(id));
      applyList(instructions);
    },

    setEnabled: (id, enabled) =>
      enqueueMutation(async () => {
        const current = get().instructions?.find((instruction) => instruction.id === id);
        if (!current) {
          return;
        }
        applyList(
          await getBackend().updateInstruction(id, current.name, current.content, enabled),
        );
      }),

    move: (id, direction) =>
      enqueueMutation(async () => {
        const current = get().instructions;
        if (!current) {
          return;
        }
        const ids = moveInstructionOrder(current, id, direction);
        if (!ids) {
          return;
        }
        applyList(await getBackend().reorderInstructions(ids));
      }),
  };
});
