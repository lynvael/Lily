import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type FormEvent,
} from "react";
import { Check, KeyRound, Loader2, X } from "lucide-react";
import { ErrorNotice } from "../../../shared/ui/ErrorNotice";
import { Button } from "../../../shared/ui/button";
import { Input } from "../../../shared/ui/input";
import { Label } from "../../../shared/ui/label";
import type { EngineProfile, ProfileInput } from "../../../shared/api/backend";
import { uiFailureFrom, type UiFailure } from "../../../shared/lib/uiFailure";
import { useProfilesStore } from "../../../entities/profile";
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
  onBusyChange?: (busy: boolean) => void;
  showHeader?: boolean;
  initialSavedMessage?: string;
}

interface SecretSectionProps {
  secretRef: string;
  locked?: boolean;
  onBusyChange?: (busy: boolean) => void;
}

function SecretSection({ secretRef, locked, onBusyChange }: SecretSectionProps) {
  const snapshot = useProfilesStore((state) => state.snapshot);
  const secretStatuses = useProfilesStore((state) => state.secretStatuses);
  const setSecretAction = useProfilesStore((state) => state.setSecret);
  const clearSecretAction = useProfilesStore((state) => state.clearSecret);
  const mountedRef = useRef(true);
  const busyRef = useRef<"set" | "clear" | null>(null);

  const [value, setValue] = useState("");
  const [busy, setBusy] = useState<"set" | "clear" | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const [secretError, setSecretError] = useState<UiFailure | null>(null);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const ref = secretRef.trim();
  const status = resolveSecretStatus(snapshot, secretStatuses, ref);
  const keyringBlocked = !status.keyringAvailable;
  const inputDisabled = keyringBlocked || busy !== null || locked === true;
  const setDisabled = inputDisabled || value.trim() === "";
  const clearDisabled = inputDisabled || !status.keyringStored;

  const onSet = async (): Promise<void> => {
    if (setDisabled || busyRef.current !== null) {
      return;
    }
    busyRef.current = "set";
    setBusy("set");
    onBusyChange?.(true);
    setMessage(null);
    setSecretError(null);
    try {
      await setSecretAction(ref, value);
      if (!mountedRef.current) {
        return;
      }
      setValue("");
      setMessage("Key stored.");
    } catch (caught) {
      if (!mountedRef.current) {
        return;
      }
      setSecretError(uiFailureFrom("secret.set", caught));
    } finally {
      busyRef.current = null;
      if (mountedRef.current) {
        setBusy(null);
      }
      onBusyChange?.(false);
    }
  };

  const onClear = async (): Promise<void> => {
    if (clearDisabled || busyRef.current !== null) {
      return;
    }
    busyRef.current = "clear";
    setBusy("clear");
    onBusyChange?.(true);
    setMessage(null);
    setSecretError(null);
    try {
      await clearSecretAction(ref);
      if (!mountedRef.current) {
        return;
      }
      setMessage("Key cleared.");
    } catch (caught) {
      if (!mountedRef.current) {
        return;
      }
      setSecretError(uiFailureFrom("secret.clear", caught));
    } finally {
      busyRef.current = null;
      if (mountedRef.current) {
        setBusy(null);
      }
      onBusyChange?.(false);
    }
  };

  const retrySecret =
    secretError === null
      ? undefined
      : !inputDisabled &&
          (secretError.operation === "secret.set"
            ? value.trim() !== ""
            : status.keyringStored)
        ? () => {
            if (secretError.operation === "secret.set") {
              void onSet();
            } else {
              void onClear();
            }
          }
        : undefined;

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
      <p className="text-xs text-muted-foreground">
        Set and Clear apply immediately and are not reverted by Cancel or Close; only
        unsaved profile fields are discarded.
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

      {locked === true && busy === null && (
        <p role="status" className="text-xs text-muted-foreground">
          Key operation in progress…
        </p>
      )}
      {message && (
        <p role="status" className="text-xs text-muted-foreground">
          {message}
        </p>
      )}
      {secretError && (
        <ErrorNotice
          operation={secretError.operation}
          diagnostic={secretError.diagnostic}
          onRetry={retrySecret}
          retrying={busy !== null}
        />
      )}
    </div>
  );
}

export function ProfileForm({
  mode,
  profile,
  onSaved,
  onCancel,
  onBusyChange,
  showHeader = true,
  initialSavedMessage,
}: ProfileFormProps) {
  const snapshot = useProfilesStore((state) => state.snapshot);
  const createProfile = useProfilesStore((state) => state.createProfile);
  const updateProfile = useProfilesStore((state) => state.updateProfile);
  const mountedRef = useRef(true);
  const savingRef = useRef(false);
  const secretBusyRef = useRef(false);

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
  const [secretBusy, setSecretBusy] = useState(false);
  const [submitError, setSubmitError] = useState<UiFailure | null>(null);
  const [savedMessage, setSavedMessage] = useState<string | null>(
    initialSavedMessage ?? null,
  );
  const busy = saving || secretBusy;

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      onBusyChange?.(false);
    };
  }, [onBusyChange]);

  const onSecretBusyChange = useCallback(
    (next: boolean): void => {
      secretBusyRef.current = next;
      if (!mountedRef.current) {
        return;
      }
      setSecretBusy(next);
      onBusyChange?.(savingRef.current || next);
    },
    [onBusyChange],
  );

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
    if (savingRef.current || secretBusyRef.current) {
      return;
    }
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
    savingRef.current = true;
    setSaving(true);
    onBusyChange?.(true);
    try {
      const saved = mode === "create" ? await createProfile(input) : await updateProfile(input);
      if (!mountedRef.current) {
        return;
      }
      setSavedMessage("Profile saved.");
      onSaved(saved);
    } catch (caught) {
      if (!mountedRef.current) {
        return;
      }
      setSubmitError(uiFailureFrom("profiles.save", caught));
    } finally {
      savingRef.current = false;
      if (mountedRef.current) {
        setSaving(false);
        onBusyChange?.(secretBusyRef.current);
      }
    }
  };

  return (
    <form
      onSubmit={(event) => void onSubmit(event)}
      className={
        showHeader
          ? "flex flex-col gap-4 rounded-lg border bg-muted/30 p-4"
          : "flex flex-col gap-4"
      }
      aria-label={mode === "create" ? "New profile" : `Edit profile ${editing?.id ?? ""}`}
    >
      {showHeader && (
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-semibold">
            {mode === "create" ? "New profile" : `Edit profile: ${editing?.id ?? ""}`}
          </h3>
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            onClick={onCancel}
            disabled={busy}
            aria-label="Close profile form"
          >
            <X aria-hidden />
          </Button>
        </div>
      )}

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
        <SecretSection
          key={keyRef}
          secretRef={keyRef}
          locked={secretBusy}
          onBusyChange={onSecretBusyChange}
        />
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
        <ErrorNotice
          operation={submitError.operation}
          diagnostic={submitError.diagnostic}
        />
      )}

      <div className="flex items-center justify-end gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={onCancel}
          disabled={busy}
        >
          {mode === "create" ? "Cancel" : "Close"}
        </Button>
        <Button type="submit" size="sm" disabled={busy || descriptorUnavailable}>
          {saving && <Loader2 className="size-3.5 animate-spin" aria-hidden />}
          {mode === "create" ? "Create profile" : "Save profile"}
        </Button>
      </div>
    </form>
  );
}
