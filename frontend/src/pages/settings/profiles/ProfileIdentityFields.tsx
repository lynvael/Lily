import { Input } from "../../../shared/ui/input";
import { Label } from "../../../shared/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "../../../shared/ui/select";
import type { EngineDescriptor } from "../../../shared/api/backend";

const PROFILE_TYPES: { value: string; label: string }[] = [
  { value: "llm", label: "LLM" },
  { value: "stt", label: "STT" },
  { value: "tts", label: "TTS" },
  { value: "decision", label: "Decision" },
];

export interface ProfileIdentityFieldsProps {
  mode: "create" | "edit";
  type: string;
  onTypeChange: (nextType: string) => void;
  id: string;
  onIdChange: (nextId: string) => void;
  idError: string | null;
  engine: string;
  onEngineChange: (nextEngine: string) => void;
  typeEngines: EngineDescriptor[];
  engineError: string | null;
  descriptor: EngineDescriptor | undefined;
  descriptorError: string | null;
  endpoint: string;
  onEndpointChange: (nextEndpoint: string) => void;
  model: string;
  onModelChange: (nextModel: string) => void;
}

export function ProfileIdentityFields({
  mode,
  type,
  onTypeChange,
  id,
  onIdChange,
  idError,
  engine,
  onEngineChange,
  typeEngines,
  engineError,
  descriptor,
  descriptorError,
  endpoint,
  onEndpointChange,
  model,
  onModelChange,
}: ProfileIdentityFieldsProps) {
  const isDecision = type === "decision";

  return (
    <>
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
            onChange={(event) => onIdChange(event.target.value)}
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
            onChange={(event) => onEndpointChange(event.target.value)}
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
            onChange={(event) => onModelChange(event.target.value)}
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
    </>
  );
}
