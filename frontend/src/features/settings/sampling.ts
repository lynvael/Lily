import type { GenerationParams, UpdateParams } from "../../lib/backend";
import { DEFAULT_MAX_TOKENS } from "../../lib/defaults.ts";

/**
 * Generation params form draft: values are strings.
 * An empty string means "not set" (sent as null, backend default applies);
 * 0 is an explicit value and is shown in the field.
 */
export interface ParamsDraft {
  temperature: string;
  topP: string;
  topK: string;
  maxTokens: string;
  presencePenalty: string;
  frequencyPenalty: string;
  seed: string;
  /** Stop sequences, comma-separated. */
  stop: string;
}

export type ParamsFieldKey = Exclude<keyof ParamsDraft, "stop">;

interface FieldSpec {
  key: ParamsFieldKey;
  label: string;
  hint: string;
  /** Inclusive; the value must be ≥ min. */
  min?: number;
  /** Inclusive; the value must be ≤ max. */
  max?: number;
  /** Strictly greater: 0 is not allowed (e.g. topP ∈ (0, 1]). */
  exclusiveMin?: number;
  integer?: boolean;
}

// Ranges mirror internal/conversation/domain/params.go (Validate()).
export const PARAM_FIELDS: FieldSpec[] = [
  { key: "temperature", label: "Temperature", hint: "0 — precise, 2 — creative", min: 0, max: 2 },
  { key: "topP", label: "Top P", hint: "Probability mass of tokens", exclusiveMin: 0, max: 1 },
  { key: "topK", label: "Top K", hint: "0 — no limit", min: 0, integer: true },
  { key: "maxTokens", label: "Max tokens", hint: "Reply length limit", min: 1, integer: true },
  {
    key: "presencePenalty",
    label: "Presence penalty",
    hint: "Penalty for topics already mentioned",
    min: -2,
    max: 2,
  },
  {
    key: "frequencyPenalty",
    label: "Frequency penalty",
    hint: "Penalty for frequent repetitions",
    min: -2,
    max: 2,
  },
  { key: "seed", label: "Seed", hint: "Reproducible replies", integer: true },
];

export function emptyParamsDraft(): ParamsDraft {
  return {
    temperature: "",
    topP: "",
    topK: "",
    maxTokens: "",
    presencePenalty: "",
    frequencyPenalty: "",
    seed: "",
    stop: "",
  };
}

/** Values from GetSettings are materialized — show them as is (0 → "0"). */
export function draftFromParams(params: GenerationParams): ParamsDraft {
  return {
    temperature: String(params.temperature),
    topP: String(params.topP),
    topK: String(params.topK),
    maxTokens: String(params.maxTokens),
    presencePenalty: String(params.presencePenalty),
    frequencyPenalty: String(params.frequencyPenalty),
    seed: params.seed === null ? "" : String(params.seed),
    stop: params.stop.join(", "),
  };
}

/** Empty field → null (valid); an explicit 0 for topP/maxTokens is rejected. */
export function validateParamsField(field: FieldSpec, raw: string): string | null {
  if (raw.trim() === "") {
    return null;
  }
  const value = Number(raw);
  if (!Number.isFinite(value)) {
    return "Enter a number";
  }
  if (field.integer) {
    if (!Number.isInteger(value)) {
      return "Whole number required";
    }
    // Go domain stores integers in int/int64; beyond 2^53−1 JS loses precision.
    if (!Number.isSafeInteger(value)) {
      return "Number is too large";
    }
  }
  if (field.exclusiveMin !== undefined && value <= field.exclusiveMin) {
    return `Value must be greater than ${field.exclusiveMin}`;
  }
  if (field.min !== undefined && value < field.min) {
    return `Minimum ${field.min}`;
  }
  if (field.max !== undefined && value > field.max) {
    return `Maximum ${field.max}`;
  }
  return null;
}

export function validateParamsDraft(
  draft: ParamsDraft,
  contextWindow = 0,
): Partial<Record<keyof ParamsDraft, string>> {
  const errors: Partial<Record<keyof ParamsDraft, string>> = {};
  for (const field of PARAM_FIELDS) {
    const message = validateParamsField(field, draft[field.key]);
    if (message) {
      errors[field.key] = message;
    }
  }
  const stopMessage = validateStop(draft.stop);
  if (stopMessage) {
    errors.stop = stopMessage;
  }
  // Backend clamps maxTokens to a quarter of context_window as well, and
  // materializes DEFAULT_MAX_TOKENS when the field is empty.
  if (contextWindow > 0 && !errors.maxTokens) {
    const limitMessage = maxTokensContextWindowError(draft.maxTokens, contextWindow);
    if (limitMessage) {
      errors.maxTokens = limitMessage;
    }
  }
  return errors;
}

export function maxTokensContextWindowError(
  raw: string,
  contextWindow: number,
): string | null {
  if (contextWindow <= 0) {
    return null;
  }
  const limit = Math.floor(contextWindow / 4);
  const effective = raw.trim() === "" ? DEFAULT_MAX_TOKENS : Number(raw);
  return effective > limit
    ? `At most ${limit} (a quarter of the ${contextWindow}-token context window)`
    : null;
}

/** domain.maxStopSequences — at most 4 strings. */
export const MAX_STOP_SEQUENCES = 4;

export function validateStop(raw: string): string | null {
  const items = raw
    .split(",")
    .map((item) => item.trim())
    .filter((item) => item !== "");
  if (items.length > MAX_STOP_SEQUENCES) {
    return `At most ${MAX_STOP_SEQUENCES} sequences`;
  }
  return null;
}

export function buildUpdateParams(draft: ParamsDraft): UpdateParams {
  const num = (raw: string): number | null => (raw.trim() === "" ? null : Number(raw));
  const seedRaw = draft.seed.trim();
  const stop = draft.stop
    .split(",")
    .map((item) => item.trim())
    .filter((item) => item !== "");
  return {
    temperature: num(draft.temperature),
    topP: num(draft.topP),
    topK: num(draft.topK),
    maxTokens: num(draft.maxTokens),
    presencePenalty: num(draft.presencePenalty),
    frequencyPenalty: num(draft.frequencyPenalty),
    stop: stop.length > 0 ? stop : null,
    seed: seedRaw === "" ? null : Number(seedRaw),
  };
}

export function draftsEqual(a: ParamsDraft, b: ParamsDraft): boolean {
  return (Object.keys(a) as (keyof ParamsDraft)[]).every((key) => a[key] === b[key]);
}
