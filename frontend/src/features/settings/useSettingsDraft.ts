import { useEffect, useMemo, useRef, useState } from "react";
import type { ProfilesSnapshot, Settings } from "../../lib/backend";
import { validateParamsDraft } from "./sampling";
import {
  contextWindowFor,
  draftValuesFromSettings,
  emptySettingsDraft,
  syncSettingsDraft,
  validateArbiterPrompt,
  validateTTSVoice,
  type DraftField,
  type DraftValues,
  type EditedDraftValues,
} from "./settingsDraft";

export function useSettingsDraft(
  settings: Settings | null,
  profilesSnapshot: ProfilesSnapshot | null,
) {
  const [draft, setDraft] = useState<DraftValues>(emptySettingsDraft);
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
    setDraft(synced.draft);
  }, [settings]);

  const updateField = <K extends DraftField>(field: K, value: DraftValues[K]): void => {
    editedDraftRef.current[field] = { value };
    setDraft((current) => ({ ...current, [field]: value }));
  };

  const contextWindow = useMemo(
    () => contextWindowFor(profilesSnapshot, draft.llmProfileId),
    [profilesSnapshot, draft.llmProfileId],
  );

  const validationErrors = useMemo(
    () => validateParamsDraft(draft.params, contextWindow),
    [draft.params, contextWindow],
  );
  const modelInvalid = Object.keys(validationErrors).length > 0;
  const ttsVoiceError = useMemo(() => validateTTSVoice(draft.ttsVoice), [draft.ttsVoice]);
  const arbiterPromptError = useMemo(
    () => validateArbiterPrompt(draft.arbiterSystemPrompt),
    [draft.arbiterSystemPrompt],
  );
  const arbiterRetortPromptError = useMemo(
    () => validateArbiterPrompt(draft.arbiterRetortPrompt),
    [draft.arbiterRetortPrompt],
  );
  const voiceInvalid =
    ttsVoiceError !== null ||
    arbiterPromptError !== null ||
    arbiterRetortPromptError !== null;
  const hasValidationErrors = modelInvalid || voiceInvalid;

  return {
    draft,
    updateField,
    contextWindow,
    validationErrors,
    modelInvalid,
    voiceInvalid,
    ttsVoiceError,
    arbiterPromptError,
    arbiterRetortPromptError,
    hasValidationErrors,
  };
}
