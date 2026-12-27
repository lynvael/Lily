import { useEffect, useRef, useState } from "react";
import { COPY_FEEDBACK_MS, writeClipboard, type CopyState } from "./clipboard";

export function useCopyFeedback(): {
  copyState: CopyState;
  copy: (text: string) => void;
} {
  const [copyState, setCopyState] = useState<CopyState>("idle");
  const resetTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const copyAttemptRef = useRef(0);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      if (resetTimerRef.current !== null) {
        clearTimeout(resetTimerRef.current);
        resetTimerRef.current = null;
      }
    };
  }, []);

  const copy = (text: string): void => {
    const attempt = ++copyAttemptRef.current;
    if (resetTimerRef.current !== null) {
      clearTimeout(resetTimerRef.current);
      resetTimerRef.current = null;
    }
    setCopyState("idle");
    void writeClipboard(text).then((ok) => {
      if (!mountedRef.current || attempt !== copyAttemptRef.current) {
        return;
      }
      setCopyState(ok ? "copied" : "failed");
      resetTimerRef.current = setTimeout(() => {
        resetTimerRef.current = null;
        if (mountedRef.current && attempt === copyAttemptRef.current) {
          setCopyState("idle");
        }
      }, COPY_FEEDBACK_MS);
    });
  };

  return { copyState, copy };
}
