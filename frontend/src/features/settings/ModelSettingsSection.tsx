import { useMemo } from "react";
import { Button } from "../../components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "../../components/ui/card";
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
import { Textarea } from "../../components/ui/textarea";
import type {
  ProfilesSnapshot,
  UpdateDefaultModelArgs,
} from "../../lib/backend";
import { useSettingsStore } from "../../stores/settingsStore";
import { ProfilesEmptyHint } from "./ProfilesEmptyHint";
import {
  buildUpdateParams,
  MAX_STOP_SEQUENCES,
  PARAM_FIELDS,
  validateParamsDraft,
  type ParamsDraft,
} from "./sampling";
import {
  contextWindowFor,
  type DraftValues,
  type UpdateDraftField,
} from "./settingsDraft";

interface ModelSettingsSectionProps {
  draft: DraftValues;
  updateField: UpdateDraftField;
  validationErrors: Partial<Record<keyof ParamsDraft, string>>;
  contextWindow: number;
  profilesSnapshot: ProfilesSnapshot | null;
  profilesLoading: boolean;
  onOpenProfiles: () => void;
}

export function ModelSettingsSection({
  draft,
  updateField,
  validationErrors,
  contextWindow,
  profilesSnapshot,
  profilesLoading,
  onOpenProfiles,
}: ModelSettingsSectionProps) {
  const updateDefaultModel = useSettingsStore((state) => state.updateDefaultModel);
  const updatePreserveThinking = useSettingsStore(
    (state) => state.updatePreserveThinking,
  );

  const llmProfiles = useMemo(
    () => profilesSnapshot?.profiles.filter((profile) => profile.type === "llm") ?? [],
    [profilesSnapshot],
  );

  const enqueueDefaultModel = (next: {
    llmProfileId: string;
    systemPrompt: string;
    params: ParamsDraft;
  }): void => {
    // Invalid values are not sent: inline errors stay visible and the last
    // saved values remain in effect.
    if (
      !next.llmProfileId ||
      Object.keys(
        validateParamsDraft(
          next.params,
          contextWindowFor(profilesSnapshot, next.llmProfileId),
        ),
      ).length > 0
    ) {
      return;
    }
    const args: UpdateDefaultModelArgs = {
      llmProfileId: next.llmProfileId,
      systemPrompt: next.systemPrompt,
      params: buildUpdateParams(next.params),
    };
    updateDefaultModel(args);
  };

  const onLlmProfileChange = (value: string): void => {
    updateField("llmProfileId", value);
    enqueueDefaultModel({
      llmProfileId: value,
      systemPrompt: draft.systemPrompt,
      params: draft.params,
    });
  };

  const onSystemPromptChange = (value: string): void => {
    updateField("systemPrompt", value);
    enqueueDefaultModel({
      llmProfileId: draft.llmProfileId,
      systemPrompt: value,
      params: draft.params,
    });
  };

  const onParamsChange = (next: ParamsDraft): void => {
    updateField("params", next);
    enqueueDefaultModel({
      llmProfileId: draft.llmProfileId,
      systemPrompt: draft.systemPrompt,
      params: next,
    });
  };

  const onPreserveThinkingChange = (checked: boolean): void => {
    updateField("preserveThinking", checked);
    updatePreserveThinking(checked);
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle>Default model</CardTitle>
        <CardDescription>
          LLM profile, system prompt and default generation parameters.
        </CardDescription>
      </CardHeader>

      <CardContent className="flex flex-col gap-5">
        <div className="flex flex-col gap-2">
          <Label htmlFor="llm-profile">LLM profile</Label>
          <Select value={draft.llmProfileId} onValueChange={onLlmProfileChange}>
            <SelectTrigger id="llm-profile" className="w-full">
              <SelectValue placeholder="Select a profile" />
            </SelectTrigger>
            <SelectContent>
              {llmProfiles.map((profile) => (
                <SelectItem key={profile.id} value={profile.id}>
                  <span className="flex items-center gap-2">
                    <span>{profile.model || profile.id}</span>
                    {profile.endpoint && (
                      <span className="text-xs text-muted-foreground">
                        {profile.endpoint}
                      </span>
                    )}
                  </span>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {llmProfiles.length === 0 && (
            <ProfilesEmptyHint
              loading={profilesLoading}
              onOpenProfiles={onOpenProfiles}
            />
          )}
        </div>

        <div className="flex flex-col gap-3 rounded-lg border bg-muted/30 p-3 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex flex-col gap-1">
            <Label>Context window</Label>
            <p className="text-xs text-muted-foreground">
              Set on the LLM profile (context_window); conversation history is
              trimmed to fit.
            </p>
          </div>
          <div className="flex shrink-0 flex-col items-start gap-1.5 sm:items-end">
            <span className="text-sm font-medium tabular-nums">
              {contextWindow > 0
                ? `${contextWindow} tokens`
                : "Not set — conversation history is not trimmed"}
            </span>
            <Button
              type="button"
              variant="link"
              size="xs"
              className="h-auto p-0"
              onClick={onOpenProfiles}
            >
              Open Engine profiles
            </Button>
          </div>
        </div>

        <div className="flex items-start justify-between gap-4 rounded-lg border bg-muted/30 p-3">
          <div className="flex flex-col gap-1">
            <Label htmlFor="preserve-thinking">Preserve reasoning</Label>
            <p id="preserve-thinking-hint" className="text-xs text-muted-foreground">
              Send saved reasoning back to the model in the conversation history.
              Applies from the next reply.
            </p>
          </div>
          <Switch
            id="preserve-thinking"
            checked={draft.preserveThinking}
            onCheckedChange={onPreserveThinkingChange}
            aria-describedby="preserve-thinking-hint"
            className="mt-0.5"
          />
        </div>

        <div className="flex flex-col gap-2">
          <Label htmlFor="system-prompt">System prompt</Label>
          <Textarea
            id="system-prompt"
            value={draft.systemPrompt}
            onChange={(event) => onSystemPromptChange(event.target.value)}
            placeholder="Define how Lily should behave…"
            rows={4}
          />
        </div>

        <fieldset className="flex flex-col gap-3">
          <legend className="mb-1 text-sm font-medium">Generation parameters</legend>
          <p className="-mt-1 text-xs text-muted-foreground">
            Leave a field empty to keep the parameter unset (null) and use the backend
            default; 0 is an explicit value.
          </p>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            {PARAM_FIELDS.map((field) => {
              const fieldError = validationErrors[field.key];
              const inputId = `params-${field.key}`;
              return (
                <div key={field.key} className="flex flex-col gap-1.5">
                  <Label htmlFor={inputId}>{field.label}</Label>
                  <Input
                    id={inputId}
                    type="number"
                    inputMode="decimal"
                    value={draft.params[field.key]}
                    min={field.min}
                    max={field.max}
                    step={field.integer ? 1 : "any"}
                    onChange={(event) =>
                      onParamsChange({ ...draft.params, [field.key]: event.target.value })
                    }
                    aria-invalid={fieldError ? true : undefined}
                    aria-describedby={
                      fieldError ? `${inputId}-error` : `${inputId}-hint`
                    }
                    placeholder="—"
                  />
                  {fieldError ? (
                    <p id={`${inputId}-error`} className="text-xs text-destructive">
                      {fieldError}
                    </p>
                  ) : (
                    <p
                      id={`${inputId}-hint`}
                      className="text-xs text-muted-foreground"
                    >
                      {field.hint}
                    </p>
                  )}
                </div>
              );
            })}

            <div className="flex flex-col gap-1.5 sm:col-span-2">
              <Label htmlFor="params-stop">Stop sequences</Label>
              <Input
                id="params-stop"
                value={draft.params.stop}
                onChange={(event) =>
                  onParamsChange({ ...draft.params, stop: event.target.value })
                }
                aria-invalid={validationErrors.stop ? true : undefined}
                aria-describedby={
                  validationErrors.stop ? "params-stop-error" : "params-stop-hint"
                }
                placeholder="For example: STOP, END"
              />
              {validationErrors.stop ? (
                <p id="params-stop-error" className="text-xs text-destructive">
                  {validationErrors.stop}
                </p>
              ) : (
                <p id="params-stop-hint" className="text-xs text-muted-foreground">
                  Stops generation on substrings, comma-separated (up to{" "}
                  {MAX_STOP_SEQUENCES}).
                </p>
              )}
            </div>
          </div>
        </fieldset>
      </CardContent>
    </Card>
  );
}
