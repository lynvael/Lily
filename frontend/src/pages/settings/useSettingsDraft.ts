import { useEffect, useMemo, useRef, useState } from "react";
import type { ProfilesSnapshot, Settings } from "../../shared/api/backend";
import { contextWindowFor } from "../../entities/model-limits";
import { defaultModelValuesFromDraft } from "./defaultModelGroup";
import { validateSettingsTabs } from "./settingsValidation";
import {
  draftValuesFromSettings,
  emptySettingsDraft,
  syncSettingsDraft,
  type DraftField,
  type DraftValues,
  type EditedDraftValues,
} from "./settingsDraft";

export function useSettingsDraft(
  settings: Settings | null,
  profilesSnapshot: ProfilesSnapshot | null,
  pendingLlmProfileId: string | null = null,
) {
  const [draft, setDraft] = useState<DraftValues>(emptySettingsDraft);
  const [explicitProfileEdited, setExplicitProfileEdited] = useState(false);
  const lastSyncedRef = useRef<Settings | null>(null);
  const editedDraftRef = useRef<EditedDraftValues>({});

  // Sync fields with loaded/saved settings without overwriting values the user
  // has edited since the previous server snapshot (autosave can be in flight).
  useEffect(() => {
    if (!settings) {
      return;
    }
    const hasPrevious = lastSyncedRef.current !== null;
    lastSyncedRef.current = settings;
    const synced = syncSettingsDraft(
      hasPrevious,
      editedDraftRef.current,
      draftValuesFromSettings(settings),
    );
    editedDraftRef.current = synced.edited;
    setExplicitProfileEdited(synced.edited.llmProfileId !== undefined);
    setDraft(synced.draft);
  }, [settings]);

  const updateField = <K extends DraftField>(field: K, value: DraftValues[K]): void => {
    editedDraftRef.current[field] = { value };
    if (field === "llmProfileId") {
      setExplicitProfileEdited(true);
    }
    setDraft((current) => ({ ...current, [field]: value }));
  };

  const effectiveLlmProfileId = explicitProfileEdited
    ? draft.llmProfileId
    : (pendingLlmProfileId ?? draft.llmProfileId);
  const contextWindow = useMemo(
    () => contextWindowFor(profilesSnapshot, effectiveLlmProfileId),
    [profilesSnapshot, effectiveLlmProfileId],
  );

  const validation = useMemo(
    () =>
      validateSettingsTabs({
        model: {
          ...defaultModelValuesFromDraft(draft),
          llmProfileId: effectiveLlmProfileId,
        },
        contextWindow,
        fragmentSilenceMs: draft.fragmentSilenceMs,
        sendSilenceMs: draft.sendSilenceMs,
        ttsVoice: draft.ttsVoice,
        arbiterSystemPrompt: draft.arbiterSystemPrompt,
        arbiterRetortPrompt: draft.arbiterRetortPrompt,
      }),
    [draft, effectiveLlmProfileId, contextWindow],
  );

  return {
    draft,
    updateField,
    effectiveLlmProfileId,
    contextWindow,
    ...validation,
  };
}
