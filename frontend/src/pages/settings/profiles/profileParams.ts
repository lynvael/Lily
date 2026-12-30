import type { EngineDescriptor, ParamSpec } from "../../../shared/api/backend";

export type ParamDraftValue = string | boolean;
export type ProfileParamsDraft = Record<string, ParamDraftValue>;

/** Radix Select does not accept an empty item value. */
export const ENUM_UNSET_VALUE = "__unset__";

export function engineDescriptor(
  engines: EngineDescriptor[],
  type: string,
  engineId: string,
): EngineDescriptor | undefined {
  return engines.find((descriptor) => descriptor.type === type && descriptor.id === engineId);
}

export function descriptorsForType(engines: EngineDescriptor[], type: string): EngineDescriptor[] {
  return engines.filter((descriptor) => descriptor.type === type);
}

export function specsForEngine(
  engines: EngineDescriptor[],
  type: string,
  engineId: string,
): ParamSpec[] {
  return engineDescriptor(engines, type, engineId)?.params ?? [];
}

function defaultValue(spec: ParamSpec): ParamDraftValue {
  const def = spec.default;
  switch (spec.kind) {
    case "boolean":
      return typeof def === "boolean" ? def : false;
    case "number":
    case "integer":
      return typeof def === "number" ? String(def) : "";
    case "enum":
      return typeof def === "string" ? def : "";
    case "string":
    default:
      if (typeof def === "string") {
        return def;
      }
      return def === undefined || def === null ? "" : String(def);
  }
}

function draftValue(spec: ParamSpec, value: unknown): ParamDraftValue {
  switch (spec.kind) {
    case "boolean":
      if (typeof value === "boolean") {
        return value;
      }
      if (typeof value === "string") {
        return value === "true";
      }
      if (typeof value === "number") {
        return value !== 0;
      }
      return Boolean(value);
    case "number":
    case "integer":
      return typeof value === "number" || typeof value === "string" ? String(value) : "";
    case "enum":
    case "string":
    default:
      if (typeof value === "string") {
        return value;
      }
      return value === undefined || value === null ? "" : String(value);
  }
}

// Existing profiles never materialize defaults for numeric params: an absent
// value means "unset" (e.g. context_window absent = no trimming).
function absentDraftValue(spec: ParamSpec): ParamDraftValue {
  if (spec.kind === "number" || spec.kind === "integer") {
    return "";
  }
  return defaultValue(spec);
}

export function defaultsDraft(specs: ParamSpec[]): ProfileParamsDraft {
  const draft: ProfileParamsDraft = {};
  for (const spec of specs) {
    draft[spec.key] = defaultValue(spec);
  }
  return draft;
}

export function draftFromProfileParams(
  specs: ParamSpec[],
  params: Record<string, unknown> | null | undefined,
): ProfileParamsDraft {
  const draft: ProfileParamsDraft = {};
  for (const spec of specs) {
    const hasParam =
      params !== null &&
      params !== undefined &&
      Object.prototype.hasOwnProperty.call(params, spec.key) &&
      params[spec.key] !== undefined &&
      params[spec.key] !== null;
    draft[spec.key] = hasParam ? draftValue(spec, params[spec.key]) : absentDraftValue(spec);
  }
  return draft;
}

export function validateProfileParams(
  specs: ParamSpec[],
  draft: ProfileParamsDraft,
): Record<string, string> {
  const errors: Record<string, string> = {};
  for (const spec of specs) {
    const value = draft[spec.key];
    if (spec.kind === "boolean") {
      continue;
    }
    if (spec.kind === "number" || spec.kind === "integer") {
      const raw = typeof value === "string" ? value : "";
      if (raw.trim() === "") {
        if (spec.required) {
          errors[spec.key] = "Required";
        }
        continue;
      }
      const num = Number(raw);
      if (!Number.isFinite(num)) {
        errors[spec.key] = "Enter a number";
        continue;
      }
      if (spec.kind === "integer") {
        if (!Number.isInteger(num)) {
          errors[spec.key] = "Whole number required";
          continue;
        }
        if (!Number.isSafeInteger(num)) {
          errors[spec.key] = "Number is too large";
          continue;
        }
      }
      if (spec.min !== undefined && num < spec.min) {
        errors[spec.key] = `Minimum ${spec.min}`;
        continue;
      }
      if (spec.max !== undefined && num > spec.max) {
        errors[spec.key] = `Maximum ${spec.max}`;
        continue;
      }
      continue;
    }
    const raw = typeof value === "string" ? value : "";
    if (spec.kind === "string") {
      if (spec.required && raw.trim() === "") {
        errors[spec.key] = "Required";
      }
      continue;
    }
    if (spec.kind === "enum") {
      if (raw === "") {
        if (spec.required) {
          errors[spec.key] = "Required";
        }
        continue;
      }
      if (!(spec.enum ?? []).some((option) => option.value === raw)) {
        errors[spec.key] = "Unsupported value";
      }
    }
  }
  return errors;
}

export function buildProfileParams(
  specs: ParamSpec[],
  draft: ProfileParamsDraft,
): Record<string, unknown> {
  const params: Record<string, unknown> = {};
  for (const spec of specs) {
    const value = draft[spec.key];
    switch (spec.kind) {
      case "boolean":
        params[spec.key] = value === true;
        break;
      case "number":
      case "integer": {
        const raw = typeof value === "string" ? value.trim() : "";
        // Empty number/integer params are omitted so the engine/default applies
        // (e.g. context_window absent = no history trimming).
        if (raw === "") {
          break;
        }
        params[spec.key] = Number(raw);
        break;
      }
      case "enum": {
        const raw = typeof value === "string" ? value : "";
        if (raw === "") {
          if (spec.default !== undefined && spec.default !== null) {
            params[spec.key] = spec.default;
          }
          break;
        }
        params[spec.key] = raw;
        break;
      }
      case "string":
      default:
        params[spec.key] = typeof value === "string" ? value : "";
        break;
    }
  }
  return params;
}
