import { test } from "node:test";
import assert from "node:assert/strict";
import type { Settings } from "../src/shared/api/backend.ts";
import {
  draftValuesFromSettings,
  emptySettingsDraft,
  syncSettingsDraft,
  validateArbiterPrompt,
  validateDictationDelays,
  validateTTSVoice,
  type EditedDraftValues,
} from "../src/pages/settings/settingsDraft.ts";

function makeSettings(overrides: Partial<Settings> = {}): Settings {
  return {
    defaultModel: {
      llmProfileId: "llm",
      systemPrompt: "prompt",
      params: {
        temperature: 0.7,
        topP: 1,
        topK: 0,
        maxTokens: 2048,
        presencePenalty: 0,
        frequencyPenalty: 0,
        stop: ["STOP", "END"],
        seed: null,
      },
    },
    sttProfile: "stt",
    ttsProfile: "tts",
    arbiterProfileId: "arb",
    arbiterSystemPrompt: "",
    arbiterDefaultPrompt: "builtin-decision",
    arbiterRetortPrompt: "",
    arbiterRetortDefaultPrompt: "builtin-retort",
    playbackVolume: 0.5,
    ttsVoice: "voice",
    bargeIn: false,
    noiseSuppression: true,
    noiseSuppressionDb: 15,
    micSensitivityDb: -50,
    fragmentSilenceMs: 200,
    sendSilenceMs: 2500,
    ttsPhraseLimitRunes: 120,
    preserveThinking: true,
    microphoneEnabled: true,
    lilyVoiceEnabled: true,
    audioInputDevice: "",
    audioOutputDevice: "",
    ...overrides,
  };
}

test("emptySettingsDraft uses backend defaults and empty fields", () => {
  const draft = emptySettingsDraft();
  assert.equal(draft.noiseSuppression, true);
  assert.equal(draft.noiseSuppressionDb, 15);
  assert.equal(draft.micSensitivityDb, -50);
  assert.equal(draft.fragmentSilenceMs, 200);
  assert.equal(draft.sendSilenceMs, 2500);
  assert.equal(draft.ttsPhraseLimitRunes, 120);
  assert.equal(draft.preserveThinking, true);
  assert.equal(draft.microphoneEnabled, true);
  assert.equal(draft.lilyVoiceEnabled, true);
  assert.equal(draft.bargeIn, true);
  assert.equal(draft.playbackVolume, 1);
  assert.equal(draft.llmProfileId, "");
  assert.equal(draft.ttsVoice, "");
  assert.equal(draft.audioInputDevice, "");
  assert.equal(draft.audioOutputDevice, "");
  assert.deepEqual(draft.params, {
    temperature: "",
    topP: "",
    topK: "",
    maxTokens: "",
    presencePenalty: "",
    frequencyPenalty: "",
    seed: "",
    stop: "",
  });
});

test("draftValuesFromSettings maps settings to form strings", () => {
  const settings = makeSettings({
    defaultModel: {
      llmProfileId: "llm",
      systemPrompt: "be kind",
      params: {
        temperature: 0,
        topP: 1,
        topK: 0,
        maxTokens: 2048,
        presencePenalty: 0,
        frequencyPenalty: 0,
        stop: ["STOP", "END"],
        seed: 0,
      },
    },
    ttsVoice: "",
    audioInputDevice: "mic-1",
  });
  const draft = draftValuesFromSettings(settings);
  assert.deepEqual(draft, {
    llmProfileId: "llm",
    systemPrompt: "be kind",
    params: {
      temperature: "0",
      topP: "1",
      topK: "0",
      maxTokens: "2048",
      presencePenalty: "0",
      frequencyPenalty: "0",
      seed: "0",
      stop: "STOP, END",
    },
    sttProfile: "stt",
    ttsProfile: "tts",
    arbiterProfileId: "arb",
    arbiterSystemPrompt: "",
    arbiterRetortPrompt: "",
    ttsVoice: "",
    bargeIn: false,
    noiseSuppression: true,
    noiseSuppressionDb: 15,
    micSensitivityDb: -50,
    fragmentSilenceMs: 200,
    sendSilenceMs: 2500,
    ttsPhraseLimitRunes: 120,
    preserveThinking: true,
    microphoneEnabled: true,
    lilyVoiceEnabled: true,
    playbackVolume: 0.5,
    audioInputDevice: "mic-1",
    audioOutputDevice: "",
  });

  const nullSeed = draftValuesFromSettings(makeSettings());
  assert.equal(nullSeed.params.seed, "");
});

test("syncSettingsDraft takes the first snapshot and clears edited entries", () => {
  const edited: EditedDraftValues = { bargeIn: { value: true } };
  const next = draftValuesFromSettings(makeSettings({ bargeIn: false }));
  const synced = syncSettingsDraft(false, edited, next);
  assert.deepEqual(synced.draft, next);
  assert.deepEqual(synced.edited, {});
  assert.deepEqual(edited, { bargeIn: { value: true } });
});

test("syncSettingsDraft keeps edited fields until the server reports their value", () => {
  const edited: EditedDraftValues = {
    bargeIn: { value: false },
    ttsVoice: { value: "" },
  };
  const stale = draftValuesFromSettings(
    makeSettings({ bargeIn: true, ttsVoice: "alice" }),
  );
  const kept = syncSettingsDraft(true, edited, stale);
  assert.equal(kept.draft.bargeIn, false);
  assert.equal(kept.draft.ttsVoice, "");
  assert.deepEqual(kept.edited, edited);

  const confirmed = draftValuesFromSettings(
    makeSettings({ bargeIn: false, ttsVoice: "" }),
  );
  const released = syncSettingsDraft(true, kept.edited, confirmed);
  assert.equal(released.draft.bargeIn, false);
  assert.equal(released.draft.ttsVoice, "");
  assert.deepEqual(released.edited, {});
});

test("syncSettingsDraft compares params structurally", () => {
  const editedParsed = draftValuesFromSettings(makeSettings()).params;
  const edited: EditedDraftValues = { params: { value: editedParsed } };
  const sameContent = draftValuesFromSettings(makeSettings());
  const same = syncSettingsDraft(true, edited, sameContent);
  assert.equal(same.draft.params, sameContent.params);
  assert.deepEqual(same.edited, {});

  const changedContent = draftValuesFromSettings(
    makeSettings({
      defaultModel: {
        ...makeSettings().defaultModel,
        params: { ...makeSettings().defaultModel.params, temperature: 1.2 },
      },
    }),
  );
  const changed = syncSettingsDraft(true, edited, changedContent);
  assert.equal(changed.draft.params.temperature, "0.7");
  assert.deepEqual(changed.edited, edited);
});

test("syncSettingsDraft preserves explicit false, 0 and empty strings from the server", () => {
  const next = draftValuesFromSettings(
    makeSettings({
      bargeIn: false,
      noiseSuppression: false,
      noiseSuppressionDb: 0,
      micSensitivityDb: 0,
      ttsPhraseLimitRunes: 20,
      preserveThinking: false,
      microphoneEnabled: false,
      lilyVoiceEnabled: false,
      playbackVolume: 0,
      arbiterProfileId: "",
      audioInputDevice: "",
      audioOutputDevice: "",
    }),
  );
  const synced = syncSettingsDraft(true, {}, next);
  assert.equal(synced.draft.bargeIn, false);
  assert.equal(synced.draft.noiseSuppression, false);
  assert.equal(synced.draft.noiseSuppressionDb, 0);
  assert.equal(synced.draft.micSensitivityDb, 0);
  assert.equal(synced.draft.ttsPhraseLimitRunes, 20);
  assert.equal(synced.draft.preserveThinking, false);
  assert.equal(synced.draft.microphoneEnabled, false);
  assert.equal(synced.draft.lilyVoiceEnabled, false);
  assert.equal(synced.draft.playbackVolume, 0);
  assert.equal(synced.draft.arbiterProfileId, "");
  assert.equal(synced.draft.audioInputDevice, "");
  assert.equal(synced.draft.audioOutputDevice, "");
  assert.deepEqual(synced.edited, {});
});

test("voice capability fields default true and map explicit false", () => {
  const empty = emptySettingsDraft();
  assert.equal(empty.microphoneEnabled, true);
  assert.equal(empty.lilyVoiceEnabled, true);

  const mapped = draftValuesFromSettings(
    makeSettings({ microphoneEnabled: false, lilyVoiceEnabled: false }),
  );
  assert.equal(mapped.microphoneEnabled, false);
  assert.equal(mapped.lilyVoiceEnabled, false);
});

test("syncSettingsDraft keeps edited capability toggles until confirmed", () => {
  const edited: EditedDraftValues = {
    microphoneEnabled: { value: false },
    lilyVoiceEnabled: { value: false },
  };
  const stale = draftValuesFromSettings(
    makeSettings({ microphoneEnabled: true, lilyVoiceEnabled: true }),
  );
  const kept = syncSettingsDraft(true, edited, stale);
  assert.equal(kept.draft.microphoneEnabled, false);
  assert.equal(kept.draft.lilyVoiceEnabled, false);
  assert.deepEqual(kept.edited, edited);

  const confirmed = draftValuesFromSettings(
    makeSettings({ microphoneEnabled: false, lilyVoiceEnabled: false }),
  );
  const released = syncSettingsDraft(true, kept.edited, confirmed);
  assert.equal(released.draft.microphoneEnabled, false);
  assert.equal(released.draft.lilyVoiceEnabled, false);
  assert.deepEqual(released.edited, {});
});

test("mic sensitivity preserves negative values and literal 0", () => {
  const mapped = draftValuesFromSettings(
    makeSettings({ micSensitivityDb: -72 }),
  );
  assert.equal(mapped.micSensitivityDb, -72);

  const zero = draftValuesFromSettings(makeSettings({ micSensitivityDb: 0 }));
  assert.equal(zero.micSensitivityDb, 0);

  const edited: EditedDraftValues = { micSensitivityDb: { value: 0 } };
  const kept = syncSettingsDraft(true, edited, draftValuesFromSettings(makeSettings()));
  assert.equal(kept.draft.micSensitivityDb, 0);
  assert.deepEqual(kept.edited, edited);

  const confirmed = syncSettingsDraft(
    true,
    kept.edited,
    draftValuesFromSettings(makeSettings({ micSensitivityDb: 0 })),
  );
  assert.equal(confirmed.draft.micSensitivityDb, 0);
  assert.deepEqual(confirmed.edited, {});
});

test("validateTTSVoice counts trimmed runes", () => {
  assert.equal(validateTTSVoice(""), null);
  assert.equal(validateTTSVoice("я".repeat(100)), null);
  assert.equal(validateTTSVoice(`  ${"я".repeat(100)}  `), null);
  assert.equal(validateTTSVoice("😀".repeat(100)), null);
  assert.equal(validateTTSVoice("я".repeat(101)), "At most 100 characters");
  assert.equal(validateTTSVoice("😀".repeat(101)), "At most 100 characters");
});

test("dictation delay validation enforces whole positive milliseconds and ordering", () => {
  assert.deepEqual(validateDictationDelays(200, 2500), {
    fragmentSilenceError: null,
    sendSilenceError: null,
  });
  assert.deepEqual(validateDictationDelays(500, 500), {
    fragmentSilenceError: null,
    sendSilenceError: null,
  });
  assert.deepEqual(validateDictationDelays(3000, 2500), {
    fragmentSilenceError: null,
    sendSilenceError: "Must be at least the fragment pause (3000 ms)",
  });
  assert.deepEqual(validateDictationDelays(Number.NaN, 2500), {
    fragmentSilenceError: "Enter a whole number of milliseconds (1 or more)",
    sendSilenceError: null,
  });
  assert.deepEqual(validateDictationDelays(0, 0), {
    fragmentSilenceError: "Enter a whole number of milliseconds (1 or more)",
    sendSilenceError: "Enter a whole number of milliseconds (1 or more)",
  });
  assert.deepEqual(validateDictationDelays(10000, 60000), {
    fragmentSilenceError: null,
    sendSilenceError: null,
  });
  assert.deepEqual(validateDictationDelays(10001, 60001), {
    fragmentSilenceError: "At most 10000 ms",
    sendSilenceError: "At most 60000 ms",
  });
});

test("validateArbiterPrompt counts raw runes without trimming", () => {
  assert.equal(validateArbiterPrompt(""), null);
  assert.equal(validateArbiterPrompt("x".repeat(8000)), null);
  assert.equal(validateArbiterPrompt(` ${"x".repeat(8000)}`), "At most 8000 characters");
  assert.equal(validateArbiterPrompt("x".repeat(8001)), "At most 8000 characters");
});
