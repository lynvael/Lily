import { test } from "node:test";
import assert from "node:assert/strict";
import type { EngineProfile, ProfilesSnapshot } from "../src/shared/api/backend.ts";
import {
  applyProfileSaved,
  isEditDialogOpen,
  startCreateEditing,
  startEditEditing,
  syncEditingProfile,
  type ProfileEditingState,
} from "../src/pages/settings/profiles/profileDialog.ts";

function makeProfile(overrides: Partial<EngineProfile> = {}): EngineProfile {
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

function makeSnapshot(profiles: EngineProfile[]): ProfilesSnapshot {
  return { profiles, engines: [], keyringAvailable: true };
}

test("inline creation transitions to the saved profile in edit mode", () => {
  const saved = makeProfile({ id: "new-profile", type: "stt" });
  const next = applyProfileSaved(startCreateEditing(), saved);

  assert.deepEqual(next, {
    mode: "edit",
    profile: saved,
    initialSavedMessage: "Profile saved.",
  });
  assert.equal(isEditDialogOpen(next), true);
  assert.equal(isEditDialogOpen(startCreateEditing()), false);
});

test("editing a profile keeps the dialog open and updates the selected snapshot", () => {
  const current: ProfileEditingState = startEditEditing(makeProfile());
  const saved = makeProfile({
    endpoint: "https://example.test/v1",
    model: "updated-model",
  });
  const next = applyProfileSaved(current, saved);

  assert.deepEqual(next, { mode: "edit", profile: saved });
  assert.equal(isEditDialogOpen(next), true);
});

test("editing after create transition strips the initial saved message", () => {
  const current: ProfileEditingState = {
    mode: "edit",
    profile: makeProfile(),
    initialSavedMessage: "Profile saved.",
  };
  const saved = makeProfile({ model: "edited-again" });
  assert.deepEqual(applyProfileSaved(current, saved), {
    mode: "edit",
    profile: saved,
  });
});

test("stale save completion after close is ignored", () => {
  const saved = makeProfile({ id: "closed-profile" });
  assert.equal(applyProfileSaved(null, saved), null);
});

test("save completion for another selected profile is ignored", () => {
  const current = startEditEditing(makeProfile({ id: "kept-profile" }));
  const saved = makeProfile({ id: "other-profile" });
  assert.equal(applyProfileSaved(current, saved), current);
});

test("save completion with the same id but a different type is ignored", () => {
  const current = startEditEditing(
    makeProfile({ id: "shared-id", type: "llm", secretRef: "LILY_LLM_SHARED_ID" }),
  );
  const saved = makeProfile({
    id: "shared-id",
    type: "stt",
    secretRef: "LILY_STT_SHARED_ID",
  });
  assert.equal(applyProfileSaved(current, saved), current);
});

test("snapshot sync updates the selected profile and keeps dialog-only state", () => {
  const original = makeProfile();
  const current: ProfileEditingState = {
    mode: "edit",
    profile: original,
    initialSavedMessage: "Profile saved.",
  };
  const latest = makeProfile({ hasSecret: true, secretSource: "keyring" });
  const synced = syncEditingProfile(current, makeSnapshot([latest]));

  assert.deepEqual(synced, {
    mode: "edit",
    profile: latest,
    initialSavedMessage: "Profile saved.",
  });
  assert.equal(syncEditingProfile(current, makeSnapshot([])), current);
  assert.equal(syncEditingProfile(current, null), current);
  assert.equal(
    syncEditingProfile(startCreateEditing(), makeSnapshot([latest]))?.mode,
    "create",
  );
});

test("snapshot sync returns the same state when the selected profile is unchanged", () => {
  const original = makeProfile();
  const current = startEditEditing(original);
  const sameProfile = makeSnapshot([original]);
  assert.equal(syncEditingProfile(current, sameProfile), current);
});
