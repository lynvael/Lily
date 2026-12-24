import { useCallback, useEffect, useRef, useState } from "react";
import type { KeyboardEvent, PointerEvent } from "react";
import { cn } from "cn";

/**
 * Drag/keyboard handle on the left edge of the statistics panel.
 * Pointer drags left to widen; ArrowLeft widens, ArrowRight narrows.
 */
export function StatsResizeHandle({
  width,
  min,
  max,
  defaultWidth,
  onResize,
}: {
  width: number;
  min: number;
  max: number;
  defaultWidth: number;
  onResize: (width: number) => void;
}) {
  const dragRef = useRef<{ pointerId: number; startX: number; startWidth: number } | null>(null);
  const previousBodyRef = useRef<{ userSelect: string; cursor: string } | null>(null);
  const [dragging, setDragging] = useState(false);

  const clamp = useCallback(
    (value: number) => Math.round(Math.min(max, Math.max(min, value))),
    [max, min],
  );

  const restoreBody = () => {
    const previous = previousBodyRef.current;
    if (!previous) {
      return;
    }
    previousBodyRef.current = null;
    document.body.style.userSelect = previous.userSelect;
    document.body.style.cursor = previous.cursor;
  };

  useEffect(() => {
    return () => {
      const previous = previousBodyRef.current;
      if (previous) {
        previousBodyRef.current = null;
        document.body.style.userSelect = previous.userSelect;
        document.body.style.cursor = previous.cursor;
      }
    };
  }, []);

  const stopDrag = (event: PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== event.pointerId) {
      return;
    }
    dragRef.current = null;
    setDragging(false);
    restoreBody();
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
  };

  const handlePointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) {
      return;
    }
    event.preventDefault();
    event.currentTarget.setPointerCapture(event.pointerId);
    dragRef.current = {
      pointerId: event.pointerId,
      startX: event.clientX,
      startWidth: width,
    };
    if (!previousBodyRef.current) {
      previousBodyRef.current = {
        userSelect: document.body.style.userSelect,
        cursor: document.body.style.cursor,
      };
    }
    document.body.style.userSelect = "none";
    document.body.style.cursor = "col-resize";
    setDragging(true);
  };

  const handlePointerMove = (event: PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== event.pointerId) {
      return;
    }
    const next = drag.startWidth + (drag.startX - event.clientX);
    const clamped = clamp(next);
    if (clamped !== width) {
      onResize(clamped);
    }
  };

  const handleLostPointerCapture = () => {
    if (dragRef.current) {
      dragRef.current = null;
      setDragging(false);
      restoreBody();
    }
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const step = event.shiftKey ? 32 : 16;
    let next: number | null = null;
    switch (event.key) {
      case "ArrowLeft":
        next = width + step;
        break;
      case "ArrowRight":
        next = width - step;
        break;
      case "Home":
        next = min;
        break;
      case "End":
        next = max;
        break;
      default:
        break;
    }
    if (next == null) {
      return;
    }
    event.preventDefault();
    const clamped = clamp(next);
    if (clamped !== width) {
      onResize(clamped);
    }
  };

  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label="Resize statistics panel"
      aria-valuemin={min}
      aria-valuemax={max}
      aria-valuenow={Math.round(width)}
      aria-valuetext={`${Math.round(width)} pixels`}
      tabIndex={0}
      data-dragging={dragging || undefined}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={stopDrag}
      onPointerCancel={stopDrag}
      onLostPointerCapture={handleLostPointerCapture}
      onDoubleClick={() => {
        const clamped = clamp(defaultWidth);
        if (clamped !== width) {
          onResize(clamped);
        }
      }}
      onKeyDown={handleKeyDown}
      title="Drag to resize · double-click to reset"
      className={cn(
        "group/handle absolute inset-y-0 left-0 z-20 flex w-1.5 cursor-col-resize touch-none items-stretch justify-center",
        "focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none",
      )}
    >
      <span
        aria-hidden="true"
        className={cn(
          "h-full w-0.5 rounded-full transition-colors",
          dragging
            ? "bg-chart-1"
            : "bg-transparent group-hover/handle:bg-primary/60 group-focus-visible/handle:bg-primary",
        )}
      />
    </div>
  );
}
