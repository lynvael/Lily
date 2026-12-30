import { test } from "node:test";
import assert from "node:assert/strict";
import type { ProfilesSnapshot } from "../src/shared/api/backend.ts";
import {
  contextWindowFor,
  maxTokensContextWindowError,
  maxTokensContextWindowLimit,
  maxTokensInputError,
  maxTokensOrDefault,
  maxTokensValueError,
} from "../src/entities/model-limits/index.ts";

function profile(id: string, params: Record<string, unknown>, type = "llm") {
  return {
    id,
    type,
    engine: "openai",
    endpoint: "",
    model: "model",
    secretRef: `LILY_LLM_${id.toUpperCase()}`,
    hasSecret: false,
    secretSource: "none",
    keyringStored: false,
    keyringAvailable: true,
    params,
  };
}

test("contextWindowFor reads a positive finite llm context_window", () => {
  const snapshot: ProfilesSnapshot = {
    profiles: [
      profile("llm", { context_window: 8192.9 }),
      profile("zero", { context_window: 0 }),
      profile("negative", { context_window: -10 }),
      profile("string", { context_window: "8192" }),
      profile("infinite", { context_window: Infinity }),
      profile("other", { context_window: 4096 }, "decision"),
    ],
    engines: [],
    keyringAvailable: true,
  };
  assert.equal(contextWindowFor(snapshot, "llm"), 8192);
  assert.equal(contextWindowFor(snapshot, "zero"), 0);
  assert.equal(contextWindowFor(snapshot, "negative"), 0);
  assert.equal(contextWindowFor(snapshot, "string"), 0);
  assert.equal(contextWindowFor(snapshot, "infinite"), 0);
  assert.equal(contextWindowFor(snapshot, "other"), 0);
  assert.equal(contextWindowFor(snapshot, "missing"), 0);
  assert.equal(contextWindowFor(null, "llm"), 0);
});

test("maxTokensInputError preserves trim, numeric, integer, range and safety edges", () => {
  const cases: Array<[string, string | null]> = [
    ["", null],
    ["   ", null],
    ["2048", null],
    ["1", null],
    [" 2048 ", null],
    ["0x10", null],
    ["1e3", null],
    ["abc", "Enter a number"],
    ["Infinity", "Enter a number"],
    ["-Infinity", "Enter a number"],
    ["1e999", "Enter a number"],
    ["1.5", "Whole number required"],
    ["0.5", "Whole number required"],
    ["1e-1", "Whole number required"],
    ["0", "Minimum 1"],
    ["-1", "Minimum 1"],
    ["9007199254740992", "Number is too large"],
    ["1e20", "Number is too large"],
  ];
  for (const [raw, expected] of cases) {
    assert.equal(maxTokensInputError(raw), expected, `raw=${JSON.stringify(raw)}`);
  }
});

test("maxTokensContextWindowError preserves default, missing context and quarter rounding", () => {
  assert.equal(maxTokensContextWindowError("999999", 0), null);
  assert.equal(maxTokensContextWindowError("999999", -1), null);
  assert.equal(maxTokensContextWindowError("999999", Number.NaN), null);
  assert.equal(maxTokensContextWindowLimit(8001), 2000);
  assert.equal(maxTokensContextWindowLimit(8000), 2000);

  assert.equal(maxTokensContextWindowError("2000", 8000), null);
  assert.equal(
    maxTokensContextWindowError("2001", 8000),
    "At most 2000 (a quarter of the 8000-token context window)",
  );
  assert.equal(
    maxTokensContextWindowError("2001", 8001),
    "At most 2000 (a quarter of the 8001-token context window)",
  );

  assert.equal(maxTokensContextWindowError("", 8192), null);
  assert.equal(maxTokensContextWindowError("   ", 8192), null);
  assert.equal(
    maxTokensContextWindowError("", 4096),
    "At most 1024 (a quarter of the 4096-token context window)",
  );
  assert.equal(
    maxTokensContextWindowError("", 8191),
    "At most 2047 (a quarter of the 8191-token context window)",
  );
  assert.equal(
    maxTokensContextWindowError("2049", 8193),
    "At most 2048 (a quarter of the 8193-token context window)",
  );
  assert.equal(maxTokensContextWindowError("abc", 8192), null);
});

test("maxTokensOrDefault preserves explicit 0 and materializes nullish values", () => {
  assert.equal(maxTokensOrDefault(null), 2048);
  assert.equal(maxTokensOrDefault(undefined), 2048);
  assert.equal(maxTokensOrDefault(0), 0);
  assert.equal(maxTokensOrDefault(1024), 1024);
});

test("numeric maxTokens validation matches the Settings string path for context windows", () => {
  const values: Array<number | null | undefined> = [
    null,
    undefined,
    0,
    -1,
    1,
    1.5,
    Number.NaN,
    Number.POSITIVE_INFINITY,
    Number.NEGATIVE_INFINITY,
    2048,
    2049,
    9007199254740991,
    9007199254740992,
    1e20,
  ];
  for (const contextWindow of [4096, 8001, 8192]) {
    for (const value of values) {
      const raw = value === null || value === undefined ? "" : String(value);
      const fromNumber = maxTokensValueError(value, contextWindow);
      const fromSettings =
        maxTokensInputError(raw) ?? maxTokensContextWindowError(raw, contextWindow);
      assert.equal(
        fromNumber,
        fromSettings,
        `value=${String(value)} context=${contextWindow}`,
      );
    }
  }
});

test("numeric maxTokens validation skips validation when the context window is missing", () => {
  assert.equal(maxTokensValueError(1.5, 0), null);
  assert.equal(maxTokensValueError(0, -1), null);
  assert.equal(maxTokensValueError(null, 0), null);
  assert.equal(maxTokensValueError(2048, 0), null);
});
