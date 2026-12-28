import { cn } from "cn";
import { useVoiceStore } from "../../stores/voiceStore";
import { useVoiceMicLevelEvents } from "./useVoiceMicLevel";

const DASH_PATTERN = "repeating-linear-gradient(90deg, currentColor 0 2px, transparent 2px 4px)";
const DASH_STYLE = { backgroundImage: DASH_PATTERN };

export function VoiceDashedLevelMeter({ className }: { className?: string }) {
  useVoiceMicLevelEvents();
  const level = useVoiceStore((state) => state.micLevel);
  const percent = Math.round(Math.min(1, Math.max(0, level)) * 100);

  return (
    <div
      aria-hidden="true"
      className={cn(
        "pointer-events-none relative h-2.5 w-24 shrink-0 select-none overflow-hidden text-destructive/30",
        className,
      )}
    >
      <div className="absolute inset-0" style={DASH_STYLE} />
      <div
        className="absolute inset-y-0 left-0 overflow-hidden text-destructive"
        style={{ width: `${percent}%` }}
      >
        <div className="h-full w-24" style={DASH_STYLE} />
      </div>
    </div>
  );
}
