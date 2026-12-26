import { useMemo, useState, type FormEvent } from "react";
import { Check, KeyRound, Loader2, X } from "lucide-react";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Label } from "../../components/ui/label";
import type { EngineProfile, ProfileInput } from "../../lib/backend";
import { errorMessage } from "../../lib/utils";
import { useProfilesStore } from "../../stores/profilesStore";
import { ProfileIdentityFields } from "./ProfileIdentityFields";
import { ProfileParamsSection } from "./ProfileParamsSection";
import {
  buildProfileParams,
  defaultsDraft,
  descriptorsForType,
  draftFromProfileParams,
  engineDescriptor,
  specsForEngine,
  validateProfileParams,
  type ParamDraftValue,
  type ProfileParamsDraft,
} from "./profileParams";
import {
  deriveSecretRef,
  isExternalSecretSource,
  resolveSecretStatus,
  secretSourceLabel,
  validateProfileId,
} from "./profileSecrets";

export interface ProfileFormProps {
  mode: "create" | "edit";
  profile?: EngineProfile;
  onSaved: (profile: EngineProfile) => void;
  onCancel: () => void;
}

interface SecretSectionProps {
  secretRef: string;
}

function SecretSection({ secretRef }: SecretSectionProps) {
  const snapshot = useProfilesStore((state) => state.snapshot);
  const secretStatuses = useProfilesStore((state) => state.secretStatuses);
  const setSecretAction = useProfilesStore((state) => state.setSecret);
  const clearSecretAction = useProfilesStore((state) => state.clearSecret);

  const [value, setValue] = useState("");
  const [busy, setBusy] = useState<"set" | "clear" | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const ref = secretRef.trim();
  const status = resolveSecretStatus(snapshot, secretStatuses, ref);
  const keyringBlocked = !status.keyringAvailable;
  const inputDisabled = keyringBlocked || busy !== null;
  const setDisabled = inputDisabled || value.trim() === "";
  const clearDisabled = inputDisabled || !status.keyringStored;

  const onSet = async (): Promise<void> => {
    if (setDisabled) {
      return;
    }
    setBusy("set");
    setMessage(null);
    setError(null);
    try {
      await setSecretAction(ref, value);
      setValue("");
      setMessage("Key stored.");
    } catch (caught) {
      setError(errorMessage(caught));
    } finally {
      setBusy(null);
    }
  };

  const onClear = async (): Promise<void> => {
    if (clearDisabled) {
      return;
    }
    setBusy("clear");
    setMessage(null);
    setError(null);
    try {
      await clearSecretAction(ref);
      setMessage("Key cleared.");
    } catch (caught) {
      setError(errorMessage(caught));
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="flex flex-col gap-3 rounded-lg border p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Label htmlFor="profile-secret-value" className="gap-1.5">
          <KeyRound className="size-4 text-muted-foreground" aria-hidden />
          API key
        </Label>
        <span
          className={
            status.hasSecret
              ? "rounded-full border border-primary/30 bg-primary/10 px-2 py-0.5 text-xs text-primary"
              : "rounded-full border px-2 py-0.5 text-xs text-muted-foreground"
          }
        >
          {secretSourceLabel(status.source)}
        </span>
      </div>

      <p className="text-xs text-muted-foreground">
        Write-only value, never shown again after saving. Stored under the key name{" "}
        <code className="rounded bg-muted px-1 py-0.5">{ref}</code>.
      </p>
      {keyringBlocked && (
        <p className="text-xs text-amber-600 dark:text-amber-400">
          Keyring is unavailable; the key is read from environment or .env only.
        </p>
      )}
      {isExternalSecretSource(status.source) && (
        <p className="text-xs text-amber-600 dark:text-amber-400">
          {status.source === "env" ? "An environment variable" : "The .env file"} currently
          provides this key and overrides the keyring. Saving a key here will not change the
          effective key while {ref} is set externally.
        </p>
      )}
      <div className="flex flex-col gap-2 sm:flex-row">
        <Input
          id="profile-secret-value"
          type="password"
          autoComplete="new-password"
          spellCheck={false}
          value={value}
          onChange={(event) => setValue(event.target.value)}
          placeholder={`New value for ${ref}`}
          disabled={inputDisabled}
          aria-label={`Secret value for ${ref}`}
        />
        <div className="flex gap-2">
          <Button
            type="button"
            size="sm"
            onClick={() => void onSet()}
            disabled={setDisabled}
          >
            {busy === "set" && <Loader2 className="size-3.5 animate-spin" aria-hidden />}
            {status.keyringStored ? "Replace" : "Set"}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void onClear()}
            disabled={clearDisabled}
          >
            {busy === "clear" && <Loader2 className="size-3.5 animate-spin" aria-hidden />}
            Clear
          </Button>
        </div>
      </div>

      {message && (
        <p role="status" className="text-xs text-muted-foreground">
          {message}
        </p>
      )}
      {error && (
        <p role="alert" className="text-xs text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}

export function ProfileForm({ mode, profile, onSaved, onCancel }: ProfileFormProps) {
  const snapshot = useProfilesStore((state) => state.snapshot);
  const createProfile = useProfilesStore((state) => state.createProfile);
  const updateProfile = useProfilesStore((state) => state.updateProfile);

  const editing = mode === "edit" ? profile : undefined;
  const engines = useMemo(() => snapshot?.engines ?? [], [snapshot]);

  const initialType = editing?.type ?? "llm";
  const initialEngine =
    editing?.engine ?? descriptorsForType(engines, initialType)[0]?.id ?? "";
  const initialSpecs = specsForEngine(engines, initialType, initialEngine);

  const [type, setType] = useState(initialType);
  const [id, setId] = useState(editing?.id ?? "");
  const [engine, setEngine] = useState(initialEngine);
  const [endpoint, setEndpoint] = useState(editing?.endpoint ?? "");
  const [model, setModel] = useState(editing?.model ?? "");
  const [params, setParams] = useState<ProfileParamsDraft>(() =>
    editing
      ? draftFromProfileParams(initialSpecs, editing.params)
      : defaultsDraft(initialSpecs),
  );
  const [submitted, setSubmitted] = useState(false);
  const [saving, setSaving] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [savedMessage, setSavedMessage] = useState<string | null>(null);

  const typeEngines = useMemo(() => descriptorsForType(engines, type), [engines, type]);
  const descriptor = useMemo(
    () => engineDescriptor(engines, type, engine),
    [engines, type, engine],
  );
  const specs = useMemo(() => descriptor?.params ?? [], [descriptor]);
  const paramsErrors = useMemo(() => validateProfileParams(specs, params), [specs, params]);

  const idProblem = validateProfileId(id);
  const idError = idProblem !== null && (submitted || id.trim() !== "") ? idProblem : null;
  const engineError = submitted && engine === "" ? "Select an engine" : null;
  const descriptorUnavailable = engine !== "" && descriptor === undefined;
  const descriptorError = descriptorUnavailable
    ? editing
      ? `Engine descriptor unavailable for "${engine}"; existing parameters are preserved and saving is disabled.`
      : `Engine descriptor unavailable for "${engine}"; select a registered engine.`
    : null;
  const derivedKeyRef = idProblem === null ? deriveSecretRef(type, id) : "";
  const keyRef = editing?.secretRef.trim() || derivedKeyRef;

  const clearFeedback = (): void => {
    setSubmitError(null);
    setSavedMessage(null);
  };

  const onTypeChange = (nextType: string): void => {
    setType(nextType);
    setSubmitted(false);
    clearFeedback();
    const nextEngines = descriptorsForType(engines, nextType);
    const nextEngine = nextEngines[0]?.id ?? "";
    setEngine(nextEngine);
    setParams(defaultsDraft(specsForEngine(engines, nextType, nextEngine)));
  };

  const onEngineChange = (nextEngine: string): void => {
    setEngine(nextEngine);
    setSubmitted(false);
    clearFeedback();
    setParams(defaultsDraft(specsForEngine(engines, type, nextEngine)));
  };

  const onParamChange = (key: string, value: ParamDraftValue): void => {
    clearFeedback();
    setParams((current) => ({ ...current, [key]: value }));
  };

  const onSubmit = async (event: FormEvent<HTMLFormElement>): Promise<void> => {
    event.preventDefault();
    setSubmitted(true);
    setSavedMessage(null);
    setSubmitError(null);
    if (idProblem !== null || engine === "" || descriptor === undefined) {
      return;
    }
    if (Object.keys(paramsErrors).length > 0) {
      return;
    }
    const input: ProfileInput = {
      id: id.trim(),
      type,
      engine,
      endpoint: endpoint.trim(),
      model: model.trim(),
      params: buildProfileParams(specs, params),
    };
    setSaving(true);
    try {
      const saved = mode === "create" ? await createProfile(input) : await updateProfile(input);
      setSavedMessage("Profile saved.");
      onSaved(saved);
    } catch (caught) {
      setSubmitError(errorMessage(caught));
    } finally {
      setSaving(false);
    }
  };

  return (
    <form
      onSubmit={(event) => void onSubmit(event)}
      className="flex flex-col gap-4 rounded-lg border bg-muted/30 p-4"
      aria-label={mode === "create" ? "New profile" : `Edit profile ${editing?.id ?? ""}`}
    >
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">
          {mode === "create" ? "New profile" : `Edit profile: ${editing?.id ?? ""}`}
        </h3>
        <Button
          type="button"
          variant="ghost"
          size="icon-xs"
          onClick={onCancel}
          aria-label="Close profile form"
        >
          <X aria-hidden />
        </Button>
      </div>

      <ProfileIdentityFields
        mode={mode}
        type={type}
        onTypeChange={onTypeChange}
        id={id}
        onIdChange={(nextId) => {
          setId(nextId);
          clearFeedback();
        }}
        idError={idError}
        engine={engine}
        onEngineChange={onEngineChange}
        typeEngines={typeEngines}
        engineError={engineError}
        descriptor={descriptor}
        descriptorError={descriptorError}
        endpoint={endpoint}
        onEndpointChange={(nextEndpoint) => {
          setEndpoint(nextEndpoint);
          clearFeedback();
        }}
        model={model}
        onModelChange={(nextModel) => {
          setModel(nextModel);
          clearFeedback();
        }}
      />

      <div className="flex flex-col gap-1.5">
        <Label>Key name</Label>
        <p
          id="profile-key-name"
          className="flex flex-wrap items-center gap-2 rounded-md border bg-muted/50 px-3 py-2 text-xs"
        >
          {keyRef ? (
            <code className="break-all">{keyRef}</code>
          ) : (
            <span className="text-muted-foreground">
              Derived from the profile type and ID once both are set.
            </span>
          )}
        </p>
        <p className="text-xs text-muted-foreground">
          Read-only, derived from the profile type and ID. The key value is stored in the OS
          keyring, or can be provided through this environment variable or a <code>.env</code>{" "}
          entry.
        </p>
      </div>

      {keyRef ? (
        <SecretSection key={keyRef} secretRef={keyRef} />
      ) : (
        <p className="text-xs text-muted-foreground">
          Enter a valid profile ID to manage the key stored under its key name.
        </p>
      )}

      <ProfileParamsSection
        specs={specs}
        params={params}
        errors={paramsErrors}
        onParamChange={onParamChange}
      />

      {savedMessage && (
        <p role="status" className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <Check className="size-3.5 text-primary" aria-hidden />
          {savedMessage}
        </p>
      )}
      {submitError && (
        <p role="alert" className="text-xs text-destructive">
          {submitError}
        </p>
      )}

      <div className="flex items-center justify-end gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onCancel}>
          {mode === "create" ? "Cancel" : "Close"}
        </Button>
        <Button type="submit" size="sm" disabled={saving || descriptorUnavailable}>
          {saving && <Loader2 className="size-3.5 animate-spin" aria-hidden />}
          {mode === "create" ? "Create profile" : "Save profile"}
        </Button>
      </div>
    </form>
  );
}
