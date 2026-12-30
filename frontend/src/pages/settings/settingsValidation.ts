import {
  validateDefaultModelValues,
  type DefaultModelValues,
} from "./defaultModelGroup.ts";
import { maxTokensContextWindowError } from "../../entities/model-limits/index.ts";
import { validateParamsDraft, type ParamsDraft } from "./sampling.ts";
import {
  validateArbiterPrompt,
  validateDictationDelays,
  validateTTSVoice,
} from "./settingsDraft.ts";

export interface SettingsValidationInput {
  model: DefaultModelValues;
  contextWindow: number;
  fragmentSilenceMs: number;
  sendSilenceMs: number;
  ttsVoice: string;
  arbiterSystemPrompt: string;
  arbiterRetortPrompt: string;
}

export interface SettingsTabValidation {
  validationErrors: Partial<Record<keyof ParamsDraft, string>>;
  maxTokensContextError: string | null;
  fragmentSilenceError: string | null;
  sendSilenceError: string | null;
  ttsVoiceError: string | null;
  arbiterPromptError: string | null;
  arbiterRetortPromptError: string | null;
  advancedInvalid: boolean;
  audioInvalid: boolean;
  voiceInvalid: boolean;
  hasValidationErrors: boolean;
}

export function validateSettingsTabs(
  input: SettingsValidationInput,
): SettingsTabValidation {
  const modelValidation = validateDefaultModelValues(
    input.model,
    input.contextWindow,
  );
  const baseParamErrors = validateParamsDraft(input.model.params, 0);
  const maxTokensContextError =
    input.contextWindow > 0 && !baseParamErrors.maxTokens
      ? maxTokensContextWindowError(input.model.params.maxTokens, input.contextWindow)
      : null;
  const { fragmentSilenceError, sendSilenceError } = validateDictationDelays(
    input.fragmentSilenceMs,
    input.sendSilenceMs,
  );
  const ttsVoiceError = validateTTSVoice(input.ttsVoice);
  const arbiterPromptError = validateArbiterPrompt(input.arbiterSystemPrompt);
  const arbiterRetortPromptError = validateArbiterPrompt(input.arbiterRetortPrompt);
  const advancedInvalid =
    Object.keys(modelValidation.paramsErrors).length > 0 ||
    arbiterPromptError !== null ||
    arbiterRetortPromptError !== null;
  const audioInvalid = fragmentSilenceError !== null || sendSilenceError !== null;
  const voiceInvalid = ttsVoiceError !== null;
  return {
    validationErrors: modelValidation.paramsErrors,
    maxTokensContextError,
    fragmentSilenceError,
    sendSilenceError,
    ttsVoiceError,
    arbiterPromptError,
    arbiterRetortPromptError,
    advancedInvalid,
    audioInvalid,
    voiceInvalid,
    hasValidationErrors: advancedInvalid || audioInvalid || voiceInvalid,
  };
}
