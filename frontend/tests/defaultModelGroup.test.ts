import { test } from "node:test";
import assert from "node:assert/strict";
import {
  applyDefaultModelEdit,
  buildDefaultModelArgs,
  defaultModelValuesFromDraft,
  validateDefaultModelValues,
  type DefaultModelValues,
} from "../src/features/settings/defaultModelGroup.ts";
import {
  emptyParamsDraft,
  type ParamsDraft,
} from "../src/features/settings/sampling.ts";

function makeParams(overrides: Partial<ParamsDraft> = {}): ParamsDraft {
  return {
    temperature: "0.7",
    topP: "1",
    topK: "0",
    maxTokens: "2048",
    presencePenalty: "0",
    frequencyPenalty: "0",
    seed: "",
    stop: "",
    ...overrides,
  };
}

function makeModel(overrides: Partial<DefaultModelValues> = {}): DefaultModelValues {
  return {
    llmProfileId: "llm",
    systemPrompt: "You are Lily.",
    params: makeParams(),
    ...overrides,
  };
}

test("buildDefaultModelArgs serializes the full group with nullable params and explicit 0", () => {
  const values = makeModel({
    systemPrompt: "Be kind.",
    params: makeParams({
      temperature: "0",
      topP: "",
      topK: "0",
      maxTokens: "2000",
      presencePenalty: "",
      frequencyPenalty: "",
      seed: "",
      stop: "STOP, END",
    }),
  });

  assert.deepEqual(buildDefaultModelArgs(values, 8192), {
    llmProfileId: "llm",
    systemPrompt: "Be kind.",
    params: {
      temperature: 0,
      topP: null,
      topK: 0,
      maxTokens: 2000,
      presencePenalty: null,
      frequencyPenalty: null,
      stop: ["STOP", "END"],
      seed: null,
    },
  });
});

test("fresh-install zero settings with an empty profile serialize without errors", () => {
  assert.deepEqual(validateDefaultModelValues(makeModel({
    llmProfileId: "",
    systemPrompt: "",
    params: emptyParamsDraft(),
  }), 0), { paramsErrors: {} });

  assert.deepEqual(
    buildDefaultModelArgs(
      makeModel({
        llmProfileId: "",
        systemPrompt: "",
        params: emptyParamsDraft(),
      }),
      0,
    ),
    {
      llmProfileId: "",
      systemPrompt: "",
      params: {
        temperature: null,
        topP: null,
        topK: null,
        maxTokens: null,
        presencePenalty: null,
        frequencyPenalty: null,
        stop: null,
        seed: null,
      },
    },
  );
});

test("buildDefaultModelArgs refuses invalid params only", () => {
  assert.equal(
    buildDefaultModelArgs(makeModel({ params: makeParams({ topP: "0" }) }), 0),
    null,
  );
  assert.equal(
    buildDefaultModelArgs(makeModel({ params: makeParams({ stop: "a,b,c,d,e" }) }), 0),
    null,
  );
  assert.notEqual(buildDefaultModelArgs(makeModel({ llmProfileId: "" }), 0), null);
});

test("context window quarter rule validates maxTokens, including the materialized default", () => {
  const tooHigh = makeModel({ params: makeParams({ maxTokens: "2001" }) });
  const validation = validateDefaultModelValues(tooHigh, 8000);
  assert.equal(
    validation.paramsErrors.maxTokens,
    "At most 2000 (a quarter of the 8000-token context window)",
  );
  assert.equal(buildDefaultModelArgs(tooHigh, 8000), null);

  assert.equal(
    buildDefaultModelArgs(makeModel({ params: makeParams({ maxTokens: "999999" }) }), 0)
      ?.params.maxTokens,
    999999,
  );
  assert.notEqual(
    buildDefaultModelArgs(makeModel({ params: makeParams({ maxTokens: "2000" }) }), 8000),
    null,
  );

  const emptySmallWindow = makeModel({ params: makeParams({ maxTokens: "" }) });
  assert.match(
    validateDefaultModelValues(emptySmallWindow, 4096).paramsErrors.maxTokens ?? "",
    /quarter of the 4096-token context window/,
  );
  const args = buildDefaultModelArgs(emptySmallWindow, 16384);
  assert.notEqual(args, null);
  assert.equal(args?.params.maxTokens, null);
});

test("applyDefaultModelEdit serializes complete payloads across Model and Advanced edits", () => {
  const resolver = (): number => 0;
  const first = applyDefaultModelEdit({
    values: makeModel({ params: makeParams({ temperature: "", seed: "" }) }),
    edit: { field: "systemPrompt", value: "Updated on Model" },
    contextWindowFor: resolver,
  });

  assert.equal(first.values.systemPrompt, "Updated on Model");
  assert.deepEqual(first.args, {
    llmProfileId: "llm",
    systemPrompt: "Updated on Model",
    params: {
      temperature: null,
      topP: 1,
      topK: 0,
      maxTokens: 2048,
      presencePenalty: 0,
      frequencyPenalty: 0,
      stop: null,
      seed: null,
    },
  });

  const second = applyDefaultModelEdit({
    values: first.values,
    edit: {
      field: "params",
      value: { ...first.values.params, temperature: "0", maxTokens: "1024" },
    },
    contextWindowFor: resolver,
  });

  assert.deepEqual(second.args, {
    llmProfileId: "llm",
    systemPrompt: "Updated on Model",
    params: {
      temperature: 0,
      topP: 1,
      topK: 0,
      maxTokens: 1024,
      presencePenalty: 0,
      frequencyPenalty: 0,
      stop: null,
      seed: null,
    },
  });
});

test("edits save with an empty LLM profile and never block Model edits on it", () => {
  const result = applyDefaultModelEdit({
    values: makeModel({
      llmProfileId: "",
      systemPrompt: "",
      params: makeParams({ temperature: "0" }),
    }),
    edit: { field: "systemPrompt", value: "Prompt without a profile" },
    contextWindowFor: () => 0,
  });
  assert.deepEqual(result.args, {
    llmProfileId: "",
    systemPrompt: "Prompt without a profile",
    params: {
      temperature: 0,
      topP: 1,
      topK: 0,
      maxTokens: 2048,
      presencePenalty: 0,
      frequencyPenalty: 0,
      stop: null,
      seed: null,
    },
  });
});

test("invalid Advanced edits block saves until fixed, then include the latest Model edit", () => {
  const resolver = (): number => 8000;
  const first = applyDefaultModelEdit({
    values: makeModel({ params: makeParams({ maxTokens: "5000" }) }),
    edit: { field: "systemPrompt", value: "Pending on Model" },
    contextWindowFor: resolver,
  });

  assert.equal(first.args, null);
  assert.equal(first.values.systemPrompt, "Pending on Model");

  const invalidParam = applyDefaultModelEdit({
    values: first.values,
    edit: {
      field: "params",
      value: { ...first.values.params, topP: "0" },
    },
    contextWindowFor: resolver,
  });
  assert.equal(invalidParam.args, null);

  const fixed = applyDefaultModelEdit({
    values: invalidParam.values,
    edit: {
      field: "params",
      value: {
        ...invalidParam.values.params,
        topP: "1",
        maxTokens: "1500",
      },
    },
    contextWindowFor: resolver,
  });
  assert.deepEqual(fixed.args, {
    llmProfileId: "llm",
    systemPrompt: "Pending on Model",
    params: {
      temperature: 0.7,
      topP: 1,
      topK: 0,
      maxTokens: 1500,
      presencePenalty: 0,
      frequencyPenalty: 0,
      stop: null,
      seed: null,
    },
  });
});

test("switching LLM profile re-validates maxTokens against the new context window", () => {
  const windows: Record<string, number> = { large: 8192, small: 4096 };
  const start = makeModel({
    llmProfileId: "large",
    params: makeParams({ maxTokens: "2000" }),
  });

  const switched = applyDefaultModelEdit({
    values: start,
    edit: { field: "llmProfileId", value: "small" },
    contextWindowFor: (id) => windows[id] ?? 0,
  });
  assert.equal(switched.contextWindow, 4096);
  assert.equal(switched.args, null);

  const fixed = applyDefaultModelEdit({
    values: switched.values,
    edit: {
      field: "params",
      value: { ...switched.values.params, maxTokens: "1024" },
    },
    contextWindowFor: (id) => windows[id] ?? 0,
  });
  assert.equal(fixed.args?.llmProfileId, "small");
  assert.equal(fixed.args?.params.maxTokens, 1024);
});

test("defaultModelValuesFromDraft copies only the default-model fields", () => {
  const values = defaultModelValuesFromDraft({
    llmProfileId: "p",
    systemPrompt: "s",
    params: makeParams(),
  });
  assert.deepEqual(values, makeModel({ llmProfileId: "p", systemPrompt: "s" }));
});
