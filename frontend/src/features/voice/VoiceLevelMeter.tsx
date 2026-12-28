import { cn } from "cn";
import { useVoiceStore } from "../../stores/voiceStore";
import { useVoiceMicLevelEvents } from "./useVoiceMicLevel";

export function VoiceLevelMeter({ className }: { className?: string }) {
  useVoiceMicLevelEvents();
  const level = useVoiceStore((state) => state.micLevel);
  const percent = Math.round(Math.min(1, Math.max(0, level)) * 100);

  return (
    <div
      aria-hidden="true"
      className={cn(
        "pointer-events-none h-1.5 w-16 select-none overflow-hidden rounded-full bg-muted",
        className,
      )}
    >
      <div
        className="h-full rounded-full bg-primary transition-[width] duration-100"
        style={{ width: `${percent}%` }}
      />
    </div>
  );
}
