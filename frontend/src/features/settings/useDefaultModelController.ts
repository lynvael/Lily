import { useEffect, useRef } from "react";
import type { ProfilesSnapshot } from "../../lib/backend";
import { useSettingsStore } from "../../stores/settingsStore";
import {
  applyDefaultModelEdit,
  defaultModelValuesFromDraft,
  type DefaultModelEdit,
  type DefaultModelValues,
} from "./defaultModelGroup";
import type { ParamsDraft } from "./sampling";
import { contextWindowFor, type DraftValues, type UpdateDraftField } from "./settingsDraft";

export interface DefaultModelController {
  changeLlmProfileId: (value: string) => void;
  changeSystemPrompt: (value: string) => void;
  changeParamField: (field: keyof ParamsDraft, value: string) => void;
}

export function useDefaultModelController(
  draft: DraftValues,
  updateField: UpdateDraftField,
  profilesSnapshot: ProfilesSnapshot | null,
): DefaultModelController {
  const updateDefaultModel = useSettingsStore((state) => state.updateDefaultModel);
  const valuesRef = useRef<DefaultModelValues>(defaultModelValuesFromDraft(draft));

  useEffect(() => {
    valuesRef.current = defaultModelValuesFromDraft(draft);
  }, [draft]);

  const apply = (edit: DefaultModelEdit): void => {
    const result = applyDefaultModelEdit({
      values: valuesRef.current,
      edit,
      contextWindowFor: (llmProfileId) => contextWindowFor(profilesSnapshot, llmProfileId),
    });
    valuesRef.current = result.values;
    updateField(edit.field, edit.value);
    if (result.args !== null) {
      updateDefaultModel(result.args);
    }
  };

  return {
    changeLlmProfileId: (value: string) => apply({ field: "llmProfileId", value }),
    changeSystemPrompt: (value: string) => apply({ field: "systemPrompt", value }),
    changeParamField: (field: keyof ParamsDraft, value: string) =>
      apply({
        field: "params",
        value: { ...valuesRef.current.params, [field]: value },
      }),
  };
}
