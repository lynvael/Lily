import type { EngineProfile, ProfilesSnapshot } from "../../../shared/api/backend";

export type ProfileEditingState =
  | { mode: "create" }
  | { mode: "edit"; profile: EngineProfile; initialSavedMessage?: string };

export function isEditDialogOpen(
  editing: ProfileEditingState | null,
): editing is Extract<ProfileEditingState, { mode: "edit" }> {
  return editing?.mode === "edit";
}

export function startCreateEditing(): ProfileEditingState {
  return { mode: "create" };
}

export function startEditEditing(profile: EngineProfile): ProfileEditingState {
  return { mode: "edit", profile };
}

export function applyProfileSaved(
  current: ProfileEditingState | null,
  saved: EngineProfile,
): ProfileEditingState | null {
  if (current === null) {
    return null;
  }
  if (current.mode === "create") {
    return {
      mode: "edit",
      profile: saved,
      initialSavedMessage: "Profile saved.",
    };
  }
  if (current.profile.type === saved.type && current.profile.id === saved.id) {
    return { mode: "edit", profile: saved };
  }
  return current;
}

export function syncEditingProfile(
  editing: ProfileEditingState | null,
  snapshot: ProfilesSnapshot | null,
): ProfileEditingState | null {
  if (editing === null || editing.mode !== "edit" || snapshot === null) {
    return editing;
  }
  const latest = snapshot.profiles.find(
    (profile) =>
      profile.type === editing.profile.type && profile.id === editing.profile.id,
  );
  if (!latest || latest === editing.profile) {
    return editing;
  }
  return { ...editing, profile: latest };
}
