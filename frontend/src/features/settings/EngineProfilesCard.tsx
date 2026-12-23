import { useEffect, useState } from "react";
import { KeyRound, Loader2, Pencil, Plus, Trash2 } from "lucide-react";
import { Button } from "../../components/ui/button";
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "../../components/ui/card";
import type { EngineProfile } from "../../lib/backend";
import { errorMessage } from "../../lib/utils";
import { useProfilesStore } from "../../stores/profilesStore";
import { ProfileForm } from "./ProfileForm";
import { secretSourceLabel, secretSourceShort } from "./profileSecrets";

const PROFILE_GROUPS = [
  { type: "llm", title: "LLM profiles", empty: "No LLM profiles yet." },
  { type: "stt", title: "STT profiles", empty: "No STT profiles yet." },
  { type: "tts", title: "TTS profiles", empty: "No TTS profiles yet." },
  { type: "decision", title: "Decision profiles", empty: "No decision profiles yet." },
];

type EditingState = { mode: "create" } | { mode: "edit"; profile: EngineProfile };

interface ConfirmDelete {
  type: string;
  id: string;
}

function profileFormKey(editing: EditingState): string {
  return editing.mode === "create" ? "create" : `${editing.profile.type}:${editing.profile.id}`;
}

function SecretBadge({ profile }: { profile: EngineProfile }) {
  if (profile.secretRef.trim() === "") {
    return (
      <span className="rounded-full border px-2 py-0.5 text-xs text-muted-foreground">
        No key needed
      </span>
    );
  }
  const source = profile.secretSource || "none";
  const title = `Secret ${profile.secretRef}: ${secretSourceLabel(source)}${
    profile.keyringStored ? " (stored in keyring)" : ""
  }`;
  return (
    <span
      title={title}
      className={
        profile.hasSecret
          ? "inline-flex items-center gap-1 rounded-full border border-primary/30 bg-primary/10 px-2 py-0.5 text-xs text-primary"
          : "inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs text-muted-foreground"
      }
    >
      <KeyRound className="size-3" aria-hidden />
      {profile.hasSecret ? `Key: ${secretSourceShort(source)}` : "Key: none"}
    </span>
  );
}

export function EngineProfilesCard() {
  const snapshot = useProfilesStore((state) => state.snapshot);
  const loading = useProfilesStore((state) => state.loading);
  const error = useProfilesStore((state) => state.error);
  const load = useProfilesStore((state) => state.load);
  const reload = useProfilesStore((state) => state.reload);
  const deleteProfile = useProfilesStore((state) => state.deleteProfile);

  const [editing, setEditing] = useState<EditingState | null>(null);
  const [confirmDelete, setConfirmDelete] = useState<ConfirmDelete | null>(null);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const [deleting, setDeleting] = useState(false);

  useEffect(() => {
    void load();
  }, [load]);

  const engines = snapshot?.engines ?? [];

  const onConfirmDelete = async (): Promise<void> => {
    if (!confirmDelete) {
      return;
    }
    const target = confirmDelete;
    setDeleting(true);
    setDeleteError(null);
    try {
      await deleteProfile(target.type, target.id);
      setConfirmDelete(null);
      setEditing((current) =>
        current?.mode === "edit" &&
        current.profile.type === target.type &&
        current.profile.id === target.id
          ? null
          : current,
      );
    } catch (caught) {
      setDeleteError(errorMessage(caught));
    } finally {
      setDeleting(false);
    }
  };

  const renderProfile = (profile: EngineProfile) => {
    const descriptor = engines.find(
      (item) => item.type === profile.type && item.id === profile.engine,
    );
    const isConfirming =
      confirmDelete?.type === profile.type && confirmDelete.id === profile.id;
    return (
      <li
        key={`${profile.type}:${profile.id}`}
        className="flex flex-col gap-2 rounded-lg border p-3"
      >
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex min-w-0 flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-sm font-medium">{profile.id}</span>
              <SecretBadge profile={profile} />
            </div>
            <div className="flex flex-col gap-0.5 text-xs text-muted-foreground">
              <span title={descriptor?.description}>
                Engine: {descriptor ? `${descriptor.displayName} (${profile.engine})` : profile.engine}
              </span>
              {profile.endpoint && (
                <span className="break-all">Endpoint: {profile.endpoint}</span>
              )}
              {profile.model && <span>Model: {profile.model}</span>}
              {profile.secretRef && <span>Secret ref: {profile.secretRef}</span>}
            </div>
          </div>

          {isConfirming ? (
            <div className="flex flex-col items-end gap-1.5">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-xs text-muted-foreground">Delete this profile?</span>
                <Button
                  type="button"
                  variant="destructive"
                  size="xs"
                  onClick={() => void onConfirmDelete()}
                  disabled={deleting}
                >
                  {deleting && <Loader2 className="size-3 animate-spin" aria-hidden />}
                  Delete
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="xs"
                  onClick={() => {
                    setConfirmDelete(null);
                    setDeleteError(null);
                  }}
                  disabled={deleting}
                >
                  Cancel
                </Button>
              </div>
              {deleteError && (
                <p role="alert" className="max-w-xs text-right text-xs text-destructive">
                  {deleteError}
                </p>
              )}
            </div>
          ) : (
            <div className="flex shrink-0 items-center gap-1">
              <Button
                type="button"
                variant="outline"
                size="xs"
                onClick={() => {
                  setEditing({ mode: "edit", profile });
                  setConfirmDelete(null);
                  setDeleteError(null);
                }}
              >
                <Pencil aria-hidden />
                Edit
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="xs"
                className="text-destructive hover:text-destructive"
                onClick={() => {
                  setConfirmDelete({ type: profile.type, id: profile.id });
                  setDeleteError(null);
                }}
              >
                <Trash2 aria-hidden />
                Delete
              </Button>
            </div>
          )}
        </div>
      </li>
    );
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle>Engine profiles</CardTitle>
        <CardDescription>
          Configure LLM, STT, TTS and decision engines and their API keys. Profiles and keys
          apply to the next message or voice turn.
        </CardDescription>
        <CardAction>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => {
              setEditing({ mode: "create" });
              setConfirmDelete(null);
              setDeleteError(null);
            }}
          >
            <Plus aria-hidden />
            Add profile
          </Button>
        </CardAction>
      </CardHeader>

      <CardContent className="flex flex-col gap-5">
        {loading && !snapshot && (
          <p className="flex items-center gap-2 text-sm text-muted-foreground">
            <Loader2 className="size-4 animate-spin" aria-hidden />
            Loading profiles…
          </p>
        )}

        {!snapshot && error && !loading && (
          <div className="flex flex-wrap items-center gap-3">
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
            <Button type="button" variant="outline" size="sm" onClick={() => void reload()}>
              Retry
            </Button>
          </div>
        )}

        {snapshot && error && (
          <div className="flex flex-wrap items-center gap-3">
            <p role="alert" className="text-xs text-destructive">
              {error}
            </p>
            <Button type="button" variant="outline" size="xs" onClick={() => void reload()}>
              Retry
            </Button>
          </div>
        )}

        {snapshot &&
          PROFILE_GROUPS.map((group) => {
            const items = snapshot.profiles.filter((profile) => profile.type === group.type);
            return (
              <section
                key={group.type}
                className="flex flex-col gap-2"
                aria-label={group.title}
              >
                <h3 className="text-sm font-medium">{group.title}</h3>
                {items.length === 0 ? (
                  <p className="text-xs text-muted-foreground">{group.empty}</p>
                ) : (
                  <ul className="flex flex-col gap-2">{items.map(renderProfile)}</ul>
                )}
              </section>
            );
          })}

        {editing && (
          <ProfileForm
            key={profileFormKey(editing)}
            mode={editing.mode}
            profile={editing.mode === "edit" ? editing.profile : undefined}
            onSaved={(saved) => setEditing({ mode: "edit", profile: saved })}
            onCancel={() => setEditing(null)}
          />
        )}
      </CardContent>
    </Card>
  );
}
