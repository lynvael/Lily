import { useState, type ReactNode } from "react";
import { X } from "lucide-react";
import { ErrorNotice } from "../../components/common/ErrorNotice";
import { Button } from "../../components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "../../components/ui/select";
import { useProfilesStore } from "../../stores/profilesStore";
import { useSettingsStore } from "../../stores/settingsStore";
import {
  deriveLlmProfileSelectorState,
  validateProfileSwitch,
} from "./llmProfileSelector";

export interface LlmProfileSelectorController {
  control: ReactNode;
  notice: ReactNode;
}

export function useLlmProfileSelector(): LlmProfileSelectorController {
  const settings = useSettingsStore((state) => state.settings);
  const settingsLoading = useSettingsStore((state) => state.loading);
  const settingsError = useSettingsStore((state) => state.error);
  const profileSwitch = useSettingsStore((state) => state.profileSwitch);
  const dismissProfileSwitchError = useSettingsStore(
    (state) => state.dismissProfileSwitchError,
  );
  const snapshot = useProfilesStore((state) => state.snapshot);
  const profilesLoading = useProfilesStore((state) => state.loading);
  const profilesError = useProfilesStore((state) => state.error);
  const [validationError, setValidationError] = useState<{
    message: string;
    settings: typeof settings;
    snapshot: typeof snapshot;
    profileSwitch: typeof profileSwitch;
  } | null>(null);
  const visibleValidationError =
    validationError !== null &&
    validationError.settings === settings &&
    validationError.snapshot === snapshot &&
    validationError.profileSwitch === profileSwitch
      ? validationError.message
      : null;

  const derived = deriveLlmProfileSelectorState({
    settings,
    settingsLoading,
    settingsError,
    snapshot,
    profilesLoading,
    profilesError,
    pendingProfileId: profileSwitch.pending ? profileSwitch.target : null,
  });

  const chooseProfile = (profileId: string): void => {
    setValidationError(null);
    const state = useSettingsStore.getState();
    const effective = state.effectiveDefaultModelArgs();
    if (effective === null) {
      return;
    }
    const conflict = validateProfileSwitch({
      effective,
      snapshot,
      targetProfileId: profileId,
    });
    if (conflict !== null) {
      setValidationError({ message: conflict, settings, snapshot, profileSwitch });
      return;
    }
    void state.selectLlmProfile(profileId);
  };

  const retryProfileId = profileSwitch.failedTarget;

  const control = (
    <Select
      value={derived.value ?? ""}
      onValueChange={chooseProfile}
      disabled={derived.disabled}
    >
      <SelectTrigger
        aria-label="LLM profile"
        title={derived.title}
        aria-busy={derived.busy || undefined}
        className="h-9 max-w-44 rounded-full px-3 text-xs"
      >
        <SelectValue placeholder={derived.placeholder} />
      </SelectTrigger>
      <SelectContent position="popper" align="end" className="max-w-72">
        {derived.options.map((option) => (
          <SelectItem key={option.id} value={option.id} title={option.title}>
            <span className="truncate">{option.label}</span>
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );

  let notice: ReactNode = null;
  if (visibleValidationError !== null) {
    notice = (
      <div
        role="alert"
        className="mt-2 flex items-start justify-between gap-3 rounded-md border border-destructive/40 bg-destructive/10 px-4 py-2.5 text-sm text-foreground"
      >
        <p className="min-w-0 flex-1 break-words">{visibleValidationError}</p>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label="Dismiss error"
          title="Dismiss error"
          onClick={() => setValidationError(null)}
        >
          <X aria-hidden />
        </Button>
      </div>
    );
  } else if (profileSwitch.error !== null || profileSwitch.failedTarget !== null) {
    notice = (
      <ErrorNotice
        operation="settings.save"
        diagnostic={profileSwitch.error ?? undefined}
        onRetry={
          retryProfileId !== null ? () => chooseProfile(retryProfileId) : undefined
        }
        onDismiss={dismissProfileSwitchError}
        className="mt-2"
      />
    );
  }

  return { control, notice };
}
