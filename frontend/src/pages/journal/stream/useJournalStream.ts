import { useCallback, useEffect, useRef, useState } from "react";
import { getBackend, type JournalSource } from "../../../shared/api/backend";
import {
  initialJournalStreamState,
  JournalStream,
  type JournalStreamState,
} from "./journalStream";

export interface JournalStreamBinding {
  state: JournalStreamState;
  setPaused: (paused: boolean) => void;
  retryLoad: () => void;
  retryLive: () => void;
}

/** Subscribes React to one JournalStream per source; disposed on unmount/source switch. */
export function useJournalStream(source: JournalSource): JournalStreamBinding {
  const [state, setState] = useState<JournalStreamState>(() =>
    initialJournalStreamState(source),
  );
  const controllerRef = useRef<JournalStream | null>(null);

  useEffect(() => {
    let active = true;
    const controller = new JournalStream({
      backend: getBackend(),
      source,
      onChange: (next) => {
        if (active) {
          setState(next);
        }
      },
    });
    controllerRef.current = controller;
    controller.start();
    return () => {
      active = false;
      controller.dispose();
      if (controllerRef.current === controller) {
        controllerRef.current = null;
      }
    };
  }, [source]);

  const effectiveState = state.source === source ? state : initialJournalStreamState(source);

  const setPaused = useCallback((paused: boolean) => {
    controllerRef.current?.setPaused(paused);
  }, []);
  const retryLoad = useCallback(() => {
    controllerRef.current?.retryLoad();
  }, []);
  const retryLive = useCallback(() => {
    controllerRef.current?.retryLive();
  }, []);

  return { state: effectiveState, setPaused, retryLoad, retryLive };
}
