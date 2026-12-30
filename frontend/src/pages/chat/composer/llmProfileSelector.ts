import type {
  EngineProfile,
  ProfilesSnapshot,
  Settings,
  UpdateDefaultModelArgs,
} from "../../../shared/api/backend.ts";
import {
  contextWindowFor,
  maxTokensContextWindowLimit,
  maxTokensOrDefault,
  maxTokensValueError,
} from "../../../entities/model-limits/index.ts";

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
  if (maxTokensValueError(input.effective.params.maxTokens, contextWindow) === null) {
    return null;
  }
  const limit = maxTokensContextWindowLimit(contextWindow);
  const currentMaxTokens = maxTokensOrDefault(input.effective.params.maxTokens);
  const label = llmProfileLabel(profile);
  return `Switching to ${label} allows at most ${limit} Max tokens (a quarter of its ${contextWindow}-token context window), but the current value is ${currentMaxTokens}. Lower Max tokens in Settings → Advanced first.`;
}
