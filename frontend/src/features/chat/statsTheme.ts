import { Activity, Cpu, GitBranch, Mic, Volume2, Wrench, type LucideIcon } from "lucide-react";

export type Tone = 1 | 2 | 3 | 4 | 5 | 6 | "neutral" | "danger";

export const TONE_BG: Record<Tone, string> = {
  1: "bg-chart-1",
  2: "bg-chart-2",
  3: "bg-chart-3",
  4: "bg-chart-4",
  5: "bg-chart-5",
  6: "bg-chart-6",
  neutral: "bg-muted",
  danger: "bg-destructive",
};

export const TONE_STROKE: Record<Tone, string> = {
  1: "stroke-chart-1",
  2: "stroke-chart-2",
  3: "stroke-chart-3",
  4: "stroke-chart-4",
  5: "stroke-chart-5",
  6: "stroke-chart-6",
  neutral: "stroke-muted",
  danger: "stroke-destructive",
};

export const TONE_TEXT: Record<Tone, string> = {
  1: "text-chart-1",
  2: "text-chart-2",
  3: "text-chart-3",
  4: "text-chart-4",
  5: "text-chart-5",
  6: "text-chart-6",
  neutral: "text-muted-foreground",
  danger: "text-destructive",
};

/** CSS color value for chart series; shadcn ChartConfig colors read these variables. */
export const TONE_CSS: Record<Tone, string> = {
  1: "var(--chart-1)",
  2: "var(--chart-2)",
  3: "var(--chart-3)",
  4: "var(--chart-4)",
  5: "var(--chart-5)",
  6: "var(--chart-6)",
  neutral: "var(--muted)",
  danger: "var(--destructive)",
};

/** Stable semantic color per usage kind. */
export function kindTone(kind: string): Tone {
  switch (kind) {
    case "llm":
      return 1;
    case "stt":
      return 2;
    case "tts":
      return 3;
    case "decision":
      return 4;
    case "tool":
      return 5;
    default:
      return 6;
  }
}

const KIND_ICONS: Record<string, LucideIcon> = {
  llm: Cpu,
  stt: Mic,
  tts: Volume2,
  decision: GitBranch,
  tool: Wrench,
};

const FALLBACK_KIND_ICON: LucideIcon = Activity;

/** Icon for a usage kind; single source shared by KPI tiles and row glyphs. */
export function kindIcon(kind: string): LucideIcon {
  return KIND_ICONS[kind] ?? FALLBACK_KIND_ICON;
}

/** Chart tone for a reply, resolved from a matching profile when known. */
export function replyTone(
  point: { profileId: string; model: string },
  profiles: { kind: string; profileId: string; model: string }[],
): Tone {
  const match = profiles.find(
    (profile) =>
      profile.profileId === point.profileId &&
      (profile.model === point.model || point.model === ""),
  );
  return match ? kindTone(match.kind) : kindTone("llm");
}

/** Tone for a time-split / outcome row key. */
export function timeRowTone(key: string): Tone {
  switch (key) {
    case "llm":
      return 1;
    case "stt":
      return 2;
    case "tts":
      return 3;
    case "decision":
      return 4;
    case "tools":
      return 5;
    default:
      return 6;
  }
}
