import { useEffect, useRef, useState } from "react";

/**
 * Trailing-throttled value: follows `value` at most once per `intervalMs`
 * (leading update fires on the next tick, then at a fixed rate while the
 * input keeps changing).
 */
export function useThrottledValue<T>(value: T, intervalMs: number): T {
  const [throttled, setThrottled] = useState(value);
  const latestRef = useRef(value);
  const lastFlushRef = useRef(0);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    latestRef.current = value;
    if (Object.is(value, throttled)) {
      if (timerRef.current !== null) {
        clearTimeout(timerRef.current);
        timerRef.current = null;
      }
      return;
    }
    if (timerRef.current !== null) {
      return;
    }
    const wait = Math.max(0, intervalMs - (Date.now() - lastFlushRef.current));
    timerRef.current = setTimeout(() => {
      timerRef.current = null;
      lastFlushRef.current = Date.now();
      setThrottled(latestRef.current);
    }, wait);
  }, [value, intervalMs, throttled]);

  useEffect(
    () => () => {
      if (timerRef.current !== null) {
        clearTimeout(timerRef.current);
        timerRef.current = null;
      }
    },
    [],
  );

  return throttled;
}
