import type { GenerationParams, UpdateParams } from "../../lib/backend";

/**
 * Черновик формы параметров генерации: значения строками.
 * Пустая строка = «не задано» (в запросе — null, применяется дефолт бэкенда);
 * 0 — явное значение, показывается в поле.
 */
export interface ParamsDraft {
  temperature: string;
  topP: string;
  topK: string;
  maxTokens: string;
  presencePenalty: string;
  frequencyPenalty: string;
  seed: string;
  /** Останов-последовательности через запятую. */
  stop: string;
}

export type ParamsFieldKey = Exclude<keyof ParamsDraft, "stop">;

interface FieldSpec {
  key: ParamsFieldKey;
  label: string;
  hint: string;
  /** Включительно; значение должно быть ≥ min. */
  min?: number;
  /** Включительно; значение должно быть ≤ max. */
  max?: number;
  /** Строго больше: 0 недопустим (например, topP ∈ (0, 1]). */
  exclusiveMin?: number;
  integer?: boolean;
}

// Диапазоны — из internal/conversation/domain/params.go (Validate()).
export const PARAM_FIELDS: FieldSpec[] = [
  { key: "temperature", label: "Temperature", hint: "0 — точно, 2 — разнообразно", min: 0, max: 2 },
  { key: "topP", label: "Top P", hint: "Вероятностная масса токенов", exclusiveMin: 0, max: 1 },
  { key: "topK", label: "Top K", hint: "0 — не ограничивать", min: 0, integer: true },
  { key: "maxTokens", label: "Max tokens", hint: "Лимит длины ответа", min: 1, integer: true },
  {
    key: "presencePenalty",
    label: "Presence penalty",
    hint: "Штраф за уже затронутые темы",
    min: -2,
    max: 2,
  },
  {
    key: "frequencyPenalty",
    label: "Frequency penalty",
    hint: "Штраф за частые повторения",
    min: -2,
    max: 2,
  },
  { key: "seed", label: "Seed", hint: "Воспроизводимость ответа", integer: true },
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

/** Значения из GetSettings материализованы — показываем как есть (0 → «0»). */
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

/** Пустое поле → null (валидно); явный 0 для topP/maxTokens отклоняется. */
export function validateParamsField(field: FieldSpec, raw: string): string | null {
  if (raw.trim() === "") {
    return null;
  }
  const value = Number(raw);
  if (!Number.isFinite(value)) {
    return "Введите число";
  }
  if (field.integer) {
    if (!Number.isInteger(value)) {
      return "Нужно целое число";
    }
    // Go-домен хранит целые в int/int64; дальше 2^53−1 JS теряет точность.
    if (!Number.isSafeInteger(value)) {
      return "Слишком большое число";
    }
  }
  if (field.exclusiveMin !== undefined && value <= field.exclusiveMin) {
    return `Значение должно быть больше ${field.exclusiveMin}`;
  }
  if (field.min !== undefined && value < field.min) {
    return `Минимум ${field.min}`;
  }
  if (field.max !== undefined && value > field.max) {
    return `Максимум ${field.max}`;
  }
  return null;
}

/** domain.maxStopSequences — не более 4 строк. */
export const MAX_STOP_SEQUENCES = 4;

export function validateStop(raw: string): string | null {
  const items = raw
    .split(",")
    .map((item) => item.trim())
    .filter((item) => item !== "");
  if (items.length > MAX_STOP_SEQUENCES) {
    return `Не более ${MAX_STOP_SEQUENCES} последовательностей`;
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
