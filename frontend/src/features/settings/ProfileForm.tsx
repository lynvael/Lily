import { useMemo, useState, type FormEvent } from "react";
import { Check, KeyRound, Loader2, X } from "lucide-react";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Label } from "../../components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "../../components/ui/select";
import { Switch } from "../../components/ui/switch";
import type { EngineProfile, ProfileInput } from "../../lib/backend";
import { errorMessage } from "../../lib/utils";
import { useProfilesStore } from "../../stores/profilesStore";
import {
  ENUM_UNSET_VALUE,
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

const PROFILE_TYPES: { value: string; label: string }[] = [
  { value: "llm", label: "LLM" },
  { value: "stt", label: "STT" },
  { value: "tts", label: "TTS" },
  { value: "decision", label: "Decision" },
];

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
  const isDecision = type === "decision";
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

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="profile-type">Type</Label>
          <Select value={type} onValueChange={onTypeChange} disabled={mode === "edit"}>
            <SelectTrigger id="profile-type" className="w-full">
              <SelectValue placeholder="Select type" />
            </SelectTrigger>
            <SelectContent>
              {PROFILE_TYPES.map((item) => (
                <SelectItem key={item.value} value={item.value}>
                  {item.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {mode === "edit" && (
            <p className="text-xs text-muted-foreground">
              Type and ID cannot be changed after creation.
            </p>
          )}
        </div>

        <div className="flex flex-col gap-1.5">
          <Label htmlFor="profile-id">Profile ID</Label>
          <Input
            id="profile-id"
            value={id}
            onChange={(event) => {
              setId(event.target.value);
              clearFeedback();
            }}
            disabled={mode === "edit"}
            placeholder={isDecision ? "jev-arbiter" : "openai-main"}
            aria-invalid={idError ? true : undefined}
            aria-describedby={idError ? "profile-id-error" : "profile-id-hint"}
          />
          {idError ? (
            <p id="profile-id-error" className="text-xs text-destructive">
              {idError}
            </p>
          ) : (
            <p id="profile-id-hint" className="text-xs text-muted-foreground">
              Unique within the profile type. Letters, digits, '-' or '_'; 1–64 characters.
            </p>
          )}
        </div>
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="profile-engine">Engine</Label>
        <Select
          value={engine}
          onValueChange={onEngineChange}
          disabled={typeEngines.length === 0}
        >
          <SelectTrigger
            id="profile-engine"
            className="w-full"
            aria-invalid={engineError || descriptorError ? true : undefined}
            aria-describedby="profile-engine-hint"
          >
            <SelectValue placeholder="Select engine" />
          </SelectTrigger>
          <SelectContent>
            {typeEngines.map((item) => (
              <SelectItem key={`${item.type}:${item.id}`} value={item.id}>
                {item.displayName || item.id}
              </SelectItem>
            ))}
            {engine !== "" && !typeEngines.some((item) => item.id === engine) && (
              <SelectItem value={engine}>{engine} (not registered)</SelectItem>
            )}
          </SelectContent>
        </Select>
        {descriptorError ? (
          <p id="profile-engine-hint" className="text-xs text-destructive">
            {descriptorError}
          </p>
        ) : engineError ? (
          <p id="profile-engine-hint" className="text-xs text-destructive">
            {engineError}
          </p>
        ) : (
          <p
            id="profile-engine-hint"
            className="text-xs text-muted-foreground"
            title={descriptor ? `${descriptor.displayName} — ${descriptor.description}` : undefined}
          >
            {descriptor
              ? `${descriptor.displayName} (${descriptor.id}): ${descriptor.description}`
              : "No engines are registered for this profile type."}
          </p>
        )}
      </div>

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="profile-endpoint">Endpoint</Label>
          <Input
            id="profile-endpoint"
            value={endpoint}
            onChange={(event) => {
              setEndpoint(event.target.value);
              clearFeedback();
            }}
            placeholder={
              isDecision ? "https://openrouter.ai/api/v1" : "https://api.openai.com/v1"
            }
            autoComplete="off"
            spellCheck={false}
          />
          <p className="text-xs text-muted-foreground">
            {isDecision
              ? "Base URL, e.g. https://openrouter.ai/api/v1 or http://127.0.0.1:8088 (POST {endpoint}/decisions)."
              : "Base URL of the provider endpoint."}
          </p>
        </div>

        <div className="flex flex-col gap-1.5">
          <Label htmlFor="profile-model">Model</Label>
          <Input
            id="profile-model"
            value={model}
            onChange={(event) => {
              setModel(event.target.value);
              clearFeedback();
            }}
            placeholder={isDecision ? "typesafe/jev-1.14" : "Model name"}
            autoComplete="off"
            spellCheck={false}
          />
          <p className="text-xs text-muted-foreground">
            {isDecision
              ? "Decision model name, e.g. typesafe/jev-1.14."
              : "Model or deployment name; may be empty for engines that fix it."}
          </p>
        </div>
      </div>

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

      {specs.length > 0 && (
        <fieldset className="flex flex-col gap-3">
          <legend className="mb-1 text-sm font-medium">Engine parameters</legend>
          <p className="-mt-1 text-xs text-muted-foreground">
            Defaults are filled in from the engine schema; the backend validates the final values.
          </p>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            {specs.map((spec) => {
              const inputId = `profile-param-${spec.key}`;
              const fieldError = paramsErrors[spec.key];
              const draftValue = params[spec.key];
              const label = (
                <>
                  {spec.label || spec.key}
                  {spec.required && (
                    <span className="text-destructive" aria-hidden>
                      *
                    </span>
                  )}
                </>
              );
              const describedBy = fieldError ? `${inputId}-error` : `${inputId}-hint`;
              const hint = spec.help ? (
                <p id={`${inputId}-hint`} className="text-xs text-muted-foreground">
                  {spec.help}
                </p>
              ) : null;
              const error = fieldError ? (
                <p id={`${inputId}-error`} className="text-xs text-destructive">
                  {fieldError}
                </p>
              ) : null;

              if (spec.kind === "boolean") {
                return (
                  <div key={spec.key} className="flex flex-col gap-1.5">
                    <div className="flex items-start justify-between gap-4">
                      <div className="flex flex-col gap-1.5">
                        <Label htmlFor={inputId}>{label}</Label>
                        {hint}
                      </div>
                      <Switch
                        id={inputId}
                        checked={draftValue === true}
                        onCheckedChange={(checked) => onParamChange(spec.key, checked)}
                        aria-describedby={spec.help ? `${inputId}-hint` : undefined}
                        className="mt-0.5"
                      />
                    </div>
                  </div>
                );
              }

              if (spec.kind === "enum") {
                const current = typeof draftValue === "string" ? draftValue : "";
                return (
                  <div key={spec.key} className="flex flex-col gap-1.5">
                    <Label htmlFor={inputId}>{label}</Label>
                    <Select
                      value={current === "" ? ENUM_UNSET_VALUE : current}
                      onValueChange={(value) =>
                        onParamChange(spec.key, value === ENUM_UNSET_VALUE ? "" : value)
                      }
                    >
                      <SelectTrigger
                        id={inputId}
                        className="w-full"
                        aria-invalid={fieldError ? true : undefined}
                        aria-describedby={spec.help || fieldError ? describedBy : undefined}
                      >
                        <SelectValue placeholder="Select value" />
                      </SelectTrigger>
                      <SelectContent>
                        {!spec.required && (
                          <SelectItem value={ENUM_UNSET_VALUE}>
                            {spec.default !== undefined && spec.default !== null
                              ? `Default (${String(spec.default)})`
                              : "Not set"}
                          </SelectItem>
                        )}
                        {(spec.enum ?? []).map((option) => (
                          <SelectItem key={option.value} value={option.value}>
                            {option.label || option.value}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    {error ?? hint}
                  </div>
                );
              }

              const isNumber = spec.kind === "number" || spec.kind === "integer";
              const textValue = typeof draftValue === "string" ? draftValue : "";
              return (
                <div key={spec.key} className="flex flex-col gap-1.5">
                  <Label htmlFor={inputId}>{label}</Label>
                  <Input
                    id={inputId}
                    type={isNumber ? "number" : "text"}
                    inputMode={
                      isNumber ? (spec.kind === "integer" ? "numeric" : "decimal") : undefined
                    }
                    value={textValue}
                    min={isNumber ? spec.min : undefined}
                    max={isNumber ? spec.max : undefined}
                    step={
                      isNumber
                        ? spec.kind === "integer"
                          ? spec.step ?? 1
                          : spec.step ?? "any"
                        : undefined
                    }
                    placeholder={isNumber ? "—" : spec.help || undefined}
                    autoComplete="off"
                    spellCheck={false}
                    onChange={(event) => onParamChange(spec.key, event.target.value)}
                    aria-invalid={fieldError ? true : undefined}
                    aria-describedby={spec.help || fieldError ? describedBy : undefined}
                  />
                  {error ?? hint}
                </div>
              );
            })}
          </div>
        </fieldset>
      )}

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
