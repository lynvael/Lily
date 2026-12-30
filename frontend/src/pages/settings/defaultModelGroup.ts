import type { UpdateDefaultModelArgs } from "../../shared/api/backend";
import {
  buildUpdateParams,
  validateParamsDraft,
  type ParamsDraft,
} from "./sampling.ts";

export interface DefaultModelValues {
  llmProfileId: string;
  systemPrompt: string;
  params: ParamsDraft;
}

export interface DefaultModelValidation {
  paramsErrors: Partial<Record<keyof ParamsDraft, string>>;
}

export function defaultModelValuesFromDraft(draft: {
  llmProfileId: string;
  systemPrompt: string;
  params: ParamsDraft;
}): DefaultModelValues {
  return {
    llmProfileId: draft.llmProfileId,
    systemPrompt: draft.systemPrompt,
    params: draft.params,
  };
}

export function validateDefaultModelValues(
  values: DefaultModelValues,
  contextWindow: number,
): DefaultModelValidation {
  return {
    paramsErrors: validateParamsDraft(values.params, contextWindow),
  };
}

export function buildDefaultModelArgs(
  values: DefaultModelValues,
  contextWindow: number,
): UpdateDefaultModelArgs | null {
  const validation = validateDefaultModelValues(values, contextWindow);
  if (Object.keys(validation.paramsErrors).length > 0) {
    return null;
  }
  return {
    llmProfileId: values.llmProfileId,
    systemPrompt: values.systemPrompt,
    params: buildUpdateParams(values.params),
  };
}

export type DefaultModelEdit =
  | { field: "llmProfileId"; value: string }
  | { field: "systemPrompt"; value: string }
  | { field: "params"; value: ParamsDraft };

export interface ApplyDefaultModelEditInput {
  values: DefaultModelValues;
  edit: DefaultModelEdit;
  contextWindowFor: (llmProfileId: string) => number;
}

export interface ApplyDefaultModelEditResult {
  values: DefaultModelValues;
  args: UpdateDefaultModelArgs | null;
  contextWindow: number;
}

export function applyDefaultModelEdit(
  input: ApplyDefaultModelEditInput,
): ApplyDefaultModelEditResult {
  const { values: current, edit } = input;
  const values: DefaultModelValues = {
    ...current,
    [edit.field]: edit.value,
  };
  const contextWindow = input.contextWindowFor(values.llmProfileId);
  return {
    values,
    args: buildDefaultModelArgs(values, contextWindow),
    contextWindow,
  };
}
