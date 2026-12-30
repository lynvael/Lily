import { test } from "node:test";
import assert from "node:assert/strict";
import type {
  EngineProfile,
  ProfilesSnapshot,
  Settings,
  UpdateDefaultModelArgs,
} from "../src/shared/api/backend.ts";
import {
  deriveLlmProfileSelectorState,
  llmProfileLabel,
  llmProfileOption,
  validateProfileSwitch,
} from "../src/pages/chat/composer/llmProfileSelector.ts";

function profile(overrides: Partial<EngineProfile> = {}): EngineProfile {
  return {
    id: "openai-main",
    type: "llm",
    engine: "openai",
    endpoint: "https://api.openai.com/v1",
    model: "gpt-4o-mini",
    secretRef: "LILY_LLM_OPENAI_MAIN",
    hasSecret: false,
    secretSource: "none",
    keyringStored: false,
    keyringAvailable: true,
    params: {},
    ...overrides,
  };
}

function snapshot(profiles: EngineProfile[]): ProfilesSnapshot {
  return { profiles, engines: [], keyringAvailable: true };
}

function settingsWithProfile(llmProfileId: string): Settings {
  return {
    defaultModel: {
      llmProfileId,
      systemPrompt: "Be brief.",
      params: {
        temperature: 0.7,
        topP: 1,
        topK: 0,
        maxTokens: 2048,
        presencePenalty: 0,
        frequencyPenalty: 0,
        stop: [],
        seed: null,
      },
    },
  } as Settings;
}

function updateArgs(
  overrides: Partial<UpdateDefaultModelArgs> = {},
): UpdateDefaultModelArgs {
  return {
    llmProfileId: "openai-main",
    systemPrompt: "Be brief.",
    params: {
      temperature: 0.7,
      topP: 1,
      topK: 0,
      maxTokens: 2048,
      presencePenalty: 0,
      frequencyPenalty: 0,
      stop: [],
      seed: null,
    },
    ...overrides,
  };
}

const baseSnapshot = snapshot([
  profile(),
  profile({
    id: "openai-fast",
    model: "gpt-4.1-mini",
    params: { context_window: 16384 },
  }),
  profile({ id: "openai-stt", type: "stt", model: "whisper-1" }),
]);

test("profile labels use model fallback to id and keep id in the title", () => {
  assert.equal(llmProfileLabel(profile()), "gpt-4o-mini");
  assert.equal(llmProfileLabel(profile({ model: "" })), "openai-main");
  assert.equal(llmProfileOption(profile()).label, "gpt-4o-mini");
  assert.equal(llmProfileOption(profile()).title, "gpt-4o-mini (openai-main)");
  assert.equal(llmProfileOption(profile({ model: "" })).title, "openai-main");

  const duplicateA = llmProfileOption(profile({ id: "a", model: "same" }));
  const duplicateB = llmProfileOption(profile({ id: "b", model: "same" }));
  assert.equal(duplicateA.label, duplicateB.label);
  assert.notEqual(duplicateA.title, duplicateB.title);
});

test("selector disabled and placeholder states distinguish loading, unavailable, empty and missing", () => {
  const loadingSettings = deriveLlmProfileSelectorState({
    settings: null,
    settingsLoading: true,
    settingsError: null,
    snapshot: null,
    profilesLoading: false,
    profilesError: null,
    pendingProfileId: null,
  });
  assert.equal(loadingSettings.disabled, true);
  assert.equal(loadingSettings.placeholder, "Loading settings…");

  const unavailableSettings = deriveLlmProfileSelectorState({
    settings: null,
    settingsLoading: false,
    settingsError: "load failed",
    snapshot: null,
    profilesLoading: false,
    profilesError: null,
    pendingProfileId: null,
  });
  assert.equal(unavailableSettings.disabled, true);
  assert.equal(unavailableSettings.placeholder, "Settings unavailable");

  const loadingProfiles = deriveLlmProfileSelectorState({
    settings: settingsWithProfile("openai-main"),
    settingsLoading: false,
    settingsError: null,
    snapshot: null,
    profilesLoading: true,
    profilesError: null,
    pendingProfileId: null,
  });
  assert.equal(loadingProfiles.disabled, true);
  assert.equal(loadingProfiles.placeholder, "Loading profiles…");

  const unavailableProfiles = deriveLlmProfileSelectorState({
    settings: settingsWithProfile("openai-main"),
    settingsLoading: false,
    settingsError: null,
    snapshot: null,
    profilesLoading: false,
    profilesError: "profile failure",
    pendingProfileId: null,
  });
  assert.equal(unavailableProfiles.disabled, true);
  assert.equal(unavailableProfiles.placeholder, "Profiles unavailable");

  const noLlmProfiles = deriveLlmProfileSelectorState({
    settings: settingsWithProfile("openai-main"),
    settingsLoading: false,
    settingsError: null,
    snapshot: snapshot([profile({ id: "stt", type: "stt", model: "whisper-1" })]),
    profilesLoading: false,
    profilesError: null,
    pendingProfileId: null,
  });
  assert.equal(noLlmProfiles.disabled, true);
  assert.equal(noLlmProfiles.placeholder, "No LLM profile");
  assert.match(noLlmProfiles.title, /Settings → Engine profiles/);
  assert.deepEqual(noLlmProfiles.options, []);

  const missingCurrent = deriveLlmProfileSelectorState({
    settings: settingsWithProfile(""),
    settingsLoading: false,
    settingsError: null,
    snapshot: baseSnapshot,
    profilesLoading: false,
    profilesError: null,
    pendingProfileId: null,
  });
  assert.equal(missingCurrent.disabled, false);
  assert.equal(missingCurrent.value, undefined);
  assert.equal(missingCurrent.placeholder, "Select a profile");
  assert.equal(
    missingCurrent.options.some((option) => option.id === "openai-stt"),
    false,
  );

  const goneCurrent = deriveLlmProfileSelectorState({
    settings: settingsWithProfile("deleted-profile"),
    settingsLoading: false,
    settingsError: null,
    snapshot: baseSnapshot,
    profilesLoading: false,
    profilesError: null,
    pendingProfileId: null,
  });
  assert.equal(goneCurrent.value, undefined);
  assert.equal(goneCurrent.disabled, false);
});

test("selector shows committed and optimistic pending targets without disabling rapid switches", () => {
  const committed = deriveLlmProfileSelectorState({
    settings: settingsWithProfile("openai-main"),
    settingsLoading: false,
    settingsError: null,
    snapshot: baseSnapshot,
    profilesLoading: false,
    profilesError: null,
    pendingProfileId: null,
  });
  assert.equal(committed.value, "openai-main");
  assert.equal(committed.busy, false);
  assert.equal(committed.disabled, false);
  assert.equal(committed.options.length, 2);

  const pending = deriveLlmProfileSelectorState({
    settings: settingsWithProfile("openai-main"),
    settingsLoading: false,
    settingsError: null,
    snapshot: baseSnapshot,
    profilesLoading: false,
    profilesError: null,
    pendingProfileId: "openai-fast",
  });
  assert.equal(pending.value, "openai-fast");
  assert.equal(pending.busy, true);
  assert.equal(pending.disabled, false);
  assert.equal(pending.title, "LLM profile: gpt-4.1-mini (openai-fast)");
});

test("target-profile context-window validation blocks an invalid Max tokens without mutating args", () => {
  const fastWindowSnapshot = snapshot([
    profile(),
    profile({
      id: "openai-fast",
      model: "gpt-4.1-mini",
      params: { context_window: 4096 },
    }),
  ]);
  const effective = updateArgs({ llmProfileId: "openai-main" });
  const before = JSON.stringify(effective);

  const conflict = validateProfileSwitch({
    effective,
    snapshot: fastWindowSnapshot,
    targetProfileId: "openai-fast",
  });
  assert.notEqual(conflict, null);
  assert.match(conflict ?? "", /1024/);
  assert.match(conflict ?? "", /2048/);
  assert.match(conflict ?? "", /Settings → Advanced/);
  assert.match(conflict ?? "", /gpt-4\.1-mini/);
  assert.equal(JSON.stringify(effective), before);
  assert.equal(effective.params.maxTokens, 2048);
  assert.equal(effective.llmProfileId, "openai-main");

  assert.equal(
    validateProfileSwitch({
      effective: updateArgs({ params: { ...effective.params, maxTokens: 1024 } }),
      snapshot: fastWindowSnapshot,
      targetProfileId: "openai-fast",
    }),
    null,
  );

  const defaultMaxTokens = validateProfileSwitch({
    effective: updateArgs({ params: { ...effective.params, maxTokens: null } }),
    snapshot: fastWindowSnapshot,
    targetProfileId: "openai-fast",
  });
  assert.match(defaultMaxTokens ?? "", /2048/);

  assert.equal(
    validateProfileSwitch({
      effective,
      snapshot: baseSnapshot,
      targetProfileId: "openai-fast",
    }),
    null,
  );
  assert.match(
    validateProfileSwitch({
      effective,
      snapshot: baseSnapshot,
      targetProfileId: "missing-profile",
    }) ?? "",
    /no longer available/,
  );
});

test("profile switch validation preserves Chat edge cases and quarter rounding", () => {
  const edgeSnapshot = snapshot([
    profile(),
    profile({ id: "odd", params: { context_window: 4095 } }),
    profile({ id: "no-context", params: {} }),
  ]);
  const base = updateArgs();
  const params = base.params;

  assert.match(
    validateProfileSwitch({
      effective: updateArgs({ params: { ...params, maxTokens: 1024 } }),
      snapshot: edgeSnapshot,
      targetProfileId: "odd",
    }) ?? "",
    /allows at most 1023 Max tokens.*4095-token context window.*current value is 1024/,
  );
  assert.equal(
    validateProfileSwitch({
      effective: updateArgs({ params: { ...params, maxTokens: 1023 } }),
      snapshot: edgeSnapshot,
      targetProfileId: "odd",
    }),
    null,
  );

  assert.match(
    validateProfileSwitch({
      effective: updateArgs({ params: { ...params, maxTokens: 0 } }),
      snapshot: edgeSnapshot,
      targetProfileId: "odd",
    }) ?? "",
    /allows at most 1023 Max tokens.*current value is 0/,
  );
  assert.match(
    validateProfileSwitch({
      effective: updateArgs({ params: { ...params, maxTokens: 1.5 } }),
      snapshot: edgeSnapshot,
      targetProfileId: "odd",
    }) ?? "",
    /allows at most 1023 Max tokens.*current value is 1\.5/,
  );

  assert.equal(
    validateProfileSwitch({
      effective: updateArgs({ params: { ...params, maxTokens: 1.5 } }),
      snapshot: edgeSnapshot,
      targetProfileId: "no-context",
    }),
    null,
  );
  assert.equal(
    validateProfileSwitch({
      effective: updateArgs({ params: { ...params, maxTokens: 2048 } }),
      snapshot: edgeSnapshot,
      targetProfileId: "no-context",
    }),
    null,
  );
});
