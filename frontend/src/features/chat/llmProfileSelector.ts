import type {
  EngineProfile,
  ProfilesSnapshot,
  Settings,
  UpdateDefaultModelArgs,
} from "../../lib/backend.ts";
import { DEFAULT_MAX_TOKENS } from "../../lib/defaults.ts";
import { validateDefaultModelValues } from "../settings/defaultModelGroup.ts";
import { contextWindowFor } from "../settings/settingsDraft.ts";

export interface LlmProfileOption {
  id: string;
  label: string;
  title: string;
}

export function llmProfileLabel(profile: EngineProfile): string {
  const model = profile.model.trim();
  return model !== "" ? model : profile.id;
}

export function llmProfileOption(profile: EngineProfile): LlmProfileOption {
  const label = llmProfileLabel(profile);
  return {
    id: profile.id,
    label,
    title: label === profile.id ? profile.id : `${label} (${profile.id})`,
  };
}

export interface LlmProfileSelectorInput {
  settings: Settings | null;
  settingsLoading: boolean;
  settingsError: string | null;
  snapshot: ProfilesSnapshot | null;
  profilesLoading: boolean;
  profilesError: string | null;
  pendingProfileId: string | null;
}

export interface LlmProfileSelectorState {
  options: LlmProfileOption[];
  value: string | undefined;
  placeholder: string;
  title: string;
  disabled: boolean;
  busy: boolean;
}

export function deriveLlmProfileSelectorState(
  input: LlmProfileSelectorInput,
): LlmProfileSelectorState {
  if (!input.settings) {
    const loading = input.settingsLoading || input.settingsError === null;
    return {
      options: [],
      value: undefined,
      placeholder: loading ? "Loading settings…" : "Settings unavailable",
      title: loading ? "Loading settings…" : "Settings could not be loaded.",
      disabled: true,
      busy: false,
    };
  }

  if (!input.snapshot) {
    const loading = input.profilesLoading || input.profilesError === null;
    return {
      options: [],
      value: undefined,
      placeholder: loading ? "Loading profiles…" : "Profiles unavailable",
      title: loading ? "Loading profiles…" : "Profiles could not be loaded.",
      disabled: true,
      busy: false,
    };
  }

  const options = input.snapshot.profiles
    .filter((profile) => profile.type === "llm")
    .map(llmProfileOption);

  if (options.length === 0) {
    return {
      options,
      value: undefined,
      placeholder: "No LLM profile",
      title: "Create an LLM profile in Settings → Engine profiles.",
      disabled: true,
      busy: false,
    };
  }

  const committed = input.settings.defaultModel.llmProfileId;
  const preferred =
    input.pendingProfileId !== null &&
    options.some((option) => option.id === input.pendingProfileId)
      ? input.pendingProfileId
      : committed;
  const selected = options.find((option) => option.id === preferred);
  const busy = input.pendingProfileId !== null;
  return {
    options,
    value: selected?.id,
    placeholder: "Select a profile",
    title: selected ? `LLM profile: ${selected.title}` : "Select an LLM profile.",
    disabled: false,
    busy,
  };
}

function paramsDraftFromUpdateArgs(args: UpdateDefaultModelArgs): {
  temperature: string;
  topP: string;
  topK: string;
  maxTokens: string;
  presencePenalty: string;
  frequencyPenalty: string;
  seed: string;
  stop: string;
} {
  const params = args.params;
  const text = (value: number | null | undefined): string =>
    value === null || value === undefined ? "" : String(value);
  return {
    temperature: text(params.temperature),
    topP: text(params.topP),
    topK: text(params.topK),
    maxTokens: text(params.maxTokens),
    presencePenalty: text(params.presencePenalty),
    frequencyPenalty: text(params.frequencyPenalty),
    seed: text(params.seed),
    stop: (params.stop ?? []).join(", "),
  };
}

export interface ProfileSwitchValidationInput {
  effective: UpdateDefaultModelArgs;
  snapshot: ProfilesSnapshot | null;
  targetProfileId: string;
}

export function validateProfileSwitch(
  input: ProfileSwitchValidationInput,
): string | null {
  const profile = input.snapshot?.profiles.find(
    (item) => item.type === "llm" && item.id === input.targetProfileId,
  );
  if (!profile || !input.snapshot) {
    return "That LLM profile is no longer available.";
  }
  const contextWindow = contextWindowFor(input.snapshot, input.targetProfileId);
  if (contextWindow <= 0) {
    return null;
  }
  const validation = validateDefaultModelValues(
    {
      llmProfileId: input.targetProfileId,
      systemPrompt: input.effective.systemPrompt,
      params: paramsDraftFromUpdateArgs(input.effective),
    },
    contextWindow,
  );
  if (!validation.paramsErrors.maxTokens) {
    return null;
  }
  const limit = Math.floor(contextWindow / 4);
  const currentMaxTokens =
    input.effective.params.maxTokens === null ||
    input.effective.params.maxTokens === undefined
      ? DEFAULT_MAX_TOKENS
      : input.effective.params.maxTokens;
  const label = llmProfileLabel(profile);
  return `Switching to ${label} allows at most ${limit} Max tokens (a quarter of its ${contextWindow}-token context window), but the current value is ${currentMaxTokens}. Lower Max tokens in Settings → Advanced first.`;
}
