import { test } from "node:test";
import assert from "node:assert/strict";
import type { DefaultModelValues } from "../src/pages/settings/defaultModelGroup.ts";
import type { ParamsDraft } from "../src/pages/settings/sampling.ts";
import {
  validateSettingsTabs,
  type SettingsValidationInput,
} from "../src/pages/settings/settingsValidation.ts";

function makeParams(overrides: Partial<ParamsDraft> = {}): ParamsDraft {
  return {
    temperature: "",
    topP: "",
    topK: "",
    maxTokens: "",
    presencePenalty: "",
    frequencyPenalty: "",
    seed: "",
    stop: "",
    ...overrides,
  };
}

function makeInput(overrides: Partial<SettingsValidationInput> = {}): SettingsValidationInput {
  return {
    model: {
      llmProfileId: "llm",
      systemPrompt: "prompt",
      params: makeParams(),
    },
    contextWindow: 16384,
    fragmentSilenceMs: 200,
    sendSilenceMs: 2500,
    ttsVoice: "",
    arbiterSystemPrompt: "",
    arbiterRetortPrompt: "",
    ...overrides,
  };
}

test("valid settings leave every tab dot off", () => {
  const result = validateSettingsTabs(makeInput());
  assert.equal(result.advancedInvalid, false);
  assert.equal(result.voiceInvalid, false);
  assert.equal(result.hasValidationErrors, false);
  assert.deepEqual(result.validationErrors, {});
  assert.equal(result.maxTokensContextError, null);
});

test("fresh-install zero settings with no LLM profile show no error state", () => {
  const result = validateSettingsTabs({
    model: {
      llmProfileId: "",
      systemPrompt: "",
      params: makeParams(),
    },
    contextWindow: 0,
    fragmentSilenceMs: 200,
    sendSilenceMs: 2500,
    ttsVoice: "",
    arbiterSystemPrompt: "",
    arbiterRetortPrompt: "",
  });
  assert.equal(result.advancedInvalid, false);
  assert.equal(result.voiceInvalid, false);
  assert.equal(result.hasValidationErrors, false);
  assert.deepEqual(result.validationErrors, {});
  assert.equal(result.maxTokensContextError, null);
});

test("an empty LLM profile does not block validation when params are valid", () => {
  const result = validateSettingsTabs(
    makeInput({
      model: {
        llmProfileId: "",
        systemPrompt: "Prompt",
        params: makeParams({ temperature: "0" }),
      },
      contextWindow: 0,
    }),
  );
  assert.equal(result.advancedInvalid, false);
  assert.equal(result.voiceInvalid, false);
  assert.equal(result.hasValidationErrors, false);
  assert.deepEqual(result.validationErrors, {});
});

test("invalid generation params light Advanced, not Voice", () => {
  const result = validateSettingsTabs(
    makeInput({
      model: {
        llmProfileId: "llm",
        systemPrompt: "prompt",
        params: makeParams({ topP: "0" }),
      },
    }),
  );
  assert.equal(result.advancedInvalid, true);
  assert.equal(result.voiceInvalid, false);
  assert.equal(result.validationErrors.topP, "Value must be greater than 0");
  assert.equal(result.maxTokensContextError, null);
  assert.equal(result.hasValidationErrors, true);
});

test("invalid arbiter prompts light Advanced even while the disclosure is closed", () => {
  const systemResult = validateSettingsTabs(
    makeInput({ arbiterSystemPrompt: "x".repeat(8001) }),
  );
  assert.equal(systemResult.advancedInvalid, true);
  assert.equal(systemResult.arbiterPromptError, "At most 8000 characters");
  assert.equal(systemResult.voiceInvalid, false);

  const retortResult = validateSettingsTabs(
    makeInput({ arbiterRetortPrompt: ` ${"x".repeat(8000)}` }),
  );
  assert.equal(retortResult.advancedInvalid, true);
  assert.equal(retortResult.arbiterRetortPromptError, "At most 8000 characters");
});

test("invalid TTS voice lights Voice only", () => {
  const result = validateSettingsTabs(makeInput({ ttsVoice: "я".repeat(101) }));
  assert.equal(result.voiceInvalid, true);
  assert.equal(result.advancedInvalid, false);
  assert.equal(result.ttsVoiceError, "At most 100 characters");
  assert.equal(result.hasValidationErrors, true);
});

test("context-window Max tokens error lights Advanced and exposes the Model cue", () => {
  const model: DefaultModelValues = {
    llmProfileId: "llm",
    systemPrompt: "prompt",
    params: makeParams({ maxTokens: "5000" }),
  };
  const result = validateSettingsTabs(
    makeInput({ model, contextWindow: 8192 }),
  );
  assert.equal(result.advancedInvalid, true);
  assert.equal(result.voiceInvalid, false);
  assert.equal(
    result.validationErrors.maxTokens,
    "At most 2048 (a quarter of the 8192-token context window)",
  );
  assert.equal(result.maxTokensContextError, result.validationErrors.maxTokens);
});

test("a base Max tokens error is not reported as a context-window cue", () => {
  const model: DefaultModelValues = {
    llmProfileId: "llm",
    systemPrompt: "prompt",
    params: makeParams({ maxTokens: "1.5" }),
  };
  const result = validateSettingsTabs(
    makeInput({ model, contextWindow: 8192 }),
  );
  assert.equal(result.advancedInvalid, true);
  assert.equal(result.validationErrors.maxTokens, "Whole number required");
  assert.equal(result.maxTokensContextError, null);
});

test("an empty Max tokens with a small context window still flags the quarter rule", () => {
  const result = validateSettingsTabs(makeInput({ contextWindow: 4096 }));
  assert.equal(result.advancedInvalid, true);
  assert.equal(
    result.validationErrors.maxTokens,
    "At most 1024 (a quarter of the 4096-token context window)",
  );
  assert.equal(result.maxTokensContextError, result.validationErrors.maxTokens);
});

test("Max tokens base errors win over context checks and edge rounding is preserved", () => {
  const validateMaxTokens = (maxTokens: string, contextWindow: number) =>
    validateSettingsTabs(
      makeInput({
        model: {
          llmProfileId: "llm",
          systemPrompt: "prompt",
          params: makeParams({ maxTokens }),
        },
        contextWindow,
      }),
    );

  const nonNumeric = validateMaxTokens("abc", 8192);
  assert.equal(nonNumeric.validationErrors.maxTokens, "Enter a number");
  assert.equal(nonNumeric.maxTokensContextError, null);

  const belowMin = validateMaxTokens("0", 8192);
  assert.equal(belowMin.validationErrors.maxTokens, "Minimum 1");
  assert.equal(belowMin.maxTokensContextError, null);

  const unsafe = validateMaxTokens("9007199254740992", 8192);
  assert.equal(unsafe.validationErrors.maxTokens, "Number is too large");
  assert.equal(unsafe.maxTokensContextError, null);

  const fractionWithoutContext = validateMaxTokens("1.5", 0);
  assert.equal(fractionWithoutContext.validationErrors.maxTokens, "Whole number required");
  assert.equal(fractionWithoutContext.maxTokensContextError, null);

  const rounded = validateMaxTokens("2001", 8001);
  assert.equal(
    rounded.validationErrors.maxTokens,
    "At most 2000 (a quarter of the 8001-token context window)",
  );
  assert.equal(rounded.maxTokensContextError, rounded.validationErrors.maxTokens);

  const withinRounded = validateMaxTokens("2000", 8001);
  assert.deepEqual(withinRounded.validationErrors, {});
  assert.equal(withinRounded.maxTokensContextError, null);
});

test("dictation delays light Audio and enforce send >= fragment", () => {
  const ok = validateSettingsTabs(makeInput());
  assert.equal(ok.audioInvalid, false);
  assert.equal(ok.fragmentSilenceError, null);
  assert.equal(ok.sendSilenceError, null);

  const equal = validateSettingsTabs(
    makeInput({ fragmentSilenceMs: 500, sendSilenceMs: 500 }),
  );
  assert.equal(equal.audioInvalid, false);

  const reversed = validateSettingsTabs(
    makeInput({ fragmentSilenceMs: 3000, sendSilenceMs: 2500 }),
  );
  assert.equal(reversed.audioInvalid, true);
  assert.equal(reversed.fragmentSilenceError, null);
  assert.equal(reversed.sendSilenceError, "Must be at least the fragment pause (3000 ms)");
  assert.equal(reversed.advancedInvalid, false);
  assert.equal(reversed.voiceInvalid, false);
  assert.equal(reversed.hasValidationErrors, true);

  const invalidFragment = validateSettingsTabs(
    makeInput({ fragmentSilenceMs: Number.NaN, sendSilenceMs: 2500 }),
  );
  assert.equal(invalidFragment.audioInvalid, true);
  assert.equal(
    invalidFragment.fragmentSilenceError,
    "Enter a whole number of milliseconds (1 or more)",
  );

  const invalidSend = validateSettingsTabs(
    makeInput({ fragmentSilenceMs: 200, sendSilenceMs: 12.5 }),
  );
  assert.equal(invalidSend.audioInvalid, true);
  assert.equal(
    invalidSend.sendSilenceError,
    "Enter a whole number of milliseconds (1 or more)",
  );
});

test("errors split across Advanced and Voice set only their dots", () => {
  const result = validateSettingsTabs(
    makeInput({
      model: {
        llmProfileId: "",
        systemPrompt: "prompt",
        params: makeParams({ stop: "a,b,c,d,e" }),
      },
      ttsVoice: "x".repeat(101),
      arbiterSystemPrompt: "y".repeat(8001),
    }),
  );
  assert.equal(result.advancedInvalid, true);
  assert.equal(result.voiceInvalid, true);
  assert.equal(result.hasValidationErrors, true);
});
