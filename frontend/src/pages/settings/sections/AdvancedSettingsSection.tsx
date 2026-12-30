import { useEffect, useMemo, useRef } from "react";
import { ChevronDown } from "lucide-react";
import { Button } from "../../../shared/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "../../../shared/ui/card";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "../../../shared/ui/collapsible";
import { Input } from "../../../shared/ui/input";
import { Label } from "../../../shared/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "../../../shared/ui/select";
import { Switch } from "../../../shared/ui/switch";
import { Textarea } from "../../../shared/ui/textarea";
import type { ProfilesSnapshot } from "../../../shared/api/backend";
import { MAX_ARBITER_PROMPT_LENGTH } from "../../../shared/api/defaults";
import { useSettingsStore } from "../../../entities/settings";
import { ProfilesEmptyHint } from "../ProfilesEmptyHint";
import {
  MAX_STOP_SEQUENCES,
  PARAM_FIELDS,
  type ParamsDraft,
} from "../sampling";
import {
  validateArbiterPrompt,
  type DraftValues,
  type UpdateDraftField,
} from "../settingsDraft";

/** Radix Select rejects empty item values: use a sentinel for "not selected". */
const NONE_VALUE = "__none__";

interface AdvancedSettingsSectionProps {
  draft: DraftValues;
  updateField: UpdateDraftField;
  validationErrors: Partial<Record<keyof ParamsDraft, string>>;
  onParamFieldChange: (field: keyof ParamsDraft, value: string) => void;
  focusField: keyof ParamsDraft | null;
  onFocusHandled: () => void;
  profilesSnapshot: ProfilesSnapshot | null;
  profilesLoading: boolean;
  onOpenProfiles: () => void;
  promptsOpen: boolean;
  onPromptsOpenChange: (open: boolean) => void;
  arbiterDefaultPrompt: string;
  arbiterRetortDefaultPrompt: string;
  arbiterPromptError: string | null;
  arbiterRetortPromptError: string | null;
}

export function AdvancedSettingsSection({
  draft,
  updateField,
  validationErrors,
  onParamFieldChange,
  focusField,
  onFocusHandled,
  profilesSnapshot,
  profilesLoading,
  onOpenProfiles,
  promptsOpen,
  onPromptsOpenChange,
  arbiterDefaultPrompt,
  arbiterRetortDefaultPrompt,
  arbiterPromptError,
  arbiterRetortPromptError,
}: AdvancedSettingsSectionProps) {
  const selectArbiterProfile = useSettingsStore((state) => state.selectArbiterProfile);
  const updateArbiterSystemPrompt = useSettingsStore(
    (state) => state.updateArbiterSystemPrompt,
  );
  const updateArbiterRetortPrompt = useSettingsStore(
    (state) => state.updateArbiterRetortPrompt,
  );
  const updateBargeIn = useSettingsStore((state) => state.updateBargeIn);

  const decisionProfiles = useMemo(
    () => profilesSnapshot?.profiles.filter((profile) => profile.type === "decision") ?? [],
    [profilesSnapshot],
  );

  const paramRefs = useRef<Partial<Record<keyof ParamsDraft, HTMLInputElement | null>>>(
    {},
  );
  useEffect(() => {
    if (!focusField) {
      return;
    }
    const input = paramRefs.current[focusField];
    if (input) {
      input.focus();
      input.scrollIntoView({ block: "center" });
      onFocusHandled();
    }
  }, [focusField, onFocusHandled]);

  const systemPromptRef = useRef<HTMLTextAreaElement>(null);
  const retortPromptRef = useRef<HTMLTextAreaElement>(null);
  const pendingPromptFocusRef = useRef<"system" | "retort" | null>(null);
  useEffect(() => {
    if (!promptsOpen) {
      return;
    }
    const target = pendingPromptFocusRef.current;
    if (!target) {
      return;
    }
    pendingPromptFocusRef.current = null;
    (target === "system" ? systemPromptRef : retortPromptRef).current?.focus();
  }, [promptsOpen]);

  const closedPromptInvalid =
    !promptsOpen && (arbiterPromptError !== null || arbiterRetortPromptError !== null);

  const onArbiterProfileChange = (value: string): void => {
    const id = value === NONE_VALUE ? "" : value;
    updateField("arbiterProfileId", id);
    selectArbiterProfile(id);
  };

  const onArbiterSystemPromptChange = (value: string): void => {
    updateField("arbiterSystemPrompt", value);
    if (validateArbiterPrompt(value) === null) {
      updateArbiterSystemPrompt(value);
    }
  };

  const onResetArbiterPrompt = (): void => {
    updateField("arbiterSystemPrompt", "");
    updateArbiterSystemPrompt("");
  };

  const onArbiterRetortPromptChange = (value: string): void => {
    updateField("arbiterRetortPrompt", value);
    if (validateArbiterPrompt(value) === null) {
      updateArbiterRetortPrompt(value);
    }
  };

  const onResetArbiterRetortPrompt = (): void => {
    updateField("arbiterRetortPrompt", "");
    updateArbiterRetortPrompt("");
  };

  const onBargeInChange = (checked: boolean): void => {
    updateField("bargeIn", checked);
    updateBargeIn(checked);
  };

  const onReviewPrompts = (): void => {
    pendingPromptFocusRef.current = arbiterPromptError !== null ? "system" : "retort";
    onPromptsOpenChange(true);
  };

  return (
    <>
      <Card>
        <CardHeader>
          <CardTitle id="generation-params-title">Generation parameters</CardTitle>
          <CardDescription>
            Leave a field empty to keep the parameter unset (null) and use the backend
            default; 0 is an explicit value.
          </CardDescription>
        </CardHeader>

        <CardContent>
          <fieldset aria-labelledby="generation-params-title" className="flex flex-col gap-4">
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              {PARAM_FIELDS.map((field) => {
                const fieldError = validationErrors[field.key];
                const inputId = `params-${field.key}`;
                return (
                  <div key={field.key} className="flex flex-col gap-1.5">
                    <Label htmlFor={inputId}>{field.label}</Label>
                    <Input
                      ref={(element) => {
                        paramRefs.current[field.key] = element;
                      }}
                      id={inputId}
                      type="number"
                      inputMode="decimal"
                      value={draft.params[field.key]}
                      min={field.min}
                      max={field.max}
                      step={field.integer ? 1 : "any"}
                      onChange={(event) =>
                        onParamFieldChange(field.key, event.target.value)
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
                  ref={(element) => {
                    paramRefs.current.stop = element;
                  }}
                  id="params-stop"
                  value={draft.params.stop}
                  onChange={(event) => onParamFieldChange("stop", event.target.value)}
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

      <Card>
        <CardHeader>
          <CardTitle>Interruptions</CardTitle>
          <CardDescription>
            Voice barge-in and the optional decision model that handles interruptions.
          </CardDescription>
        </CardHeader>

        <CardContent className="flex flex-col gap-5">
          <div className="flex items-start justify-between gap-4">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="barge-in">Voice barge-in (hands-free)</Label>
              <p id="barge-in-hint" className="text-xs text-muted-foreground">
                Lets you interrupt Lily while she is thinking or speaking — playback
                volume dips immediately when you start talking, and works with speakers
                or headphones. Lily cancels her own voice from the microphone; turn off
                for half-duplex if she still interrupts herself. A headset&apos;s
                hardware mute switch isn&apos;t visible to Lily, so barge-in cannot work
                while muted.
              </p>
            </div>
            <Switch
              id="barge-in"
              checked={draft.bargeIn}
              onCheckedChange={onBargeInChange}
              aria-describedby="barge-in-hint"
              className="mt-0.5"
            />
          </div>

          <div className="flex flex-col gap-2">
            <Label htmlFor="arbiter-profile">Decision model (interruption arbiter)</Label>
            <Select
              value={draft.arbiterProfileId || NONE_VALUE}
              onValueChange={onArbiterProfileChange}
            >
              <SelectTrigger id="arbiter-profile" className="w-full">
                <SelectValue placeholder="None" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE_VALUE}>
                  None (treat interruption as a new message)
                </SelectItem>
                {decisionProfiles.map((profile) => (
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
            {decisionProfiles.length === 0 && (
              <ProfilesEmptyHint
                loading={profilesLoading}
                onOpenProfiles={onOpenProfiles}
              />
            )}
            <p className="text-xs text-muted-foreground">
              Optional decision model that picks yield, continue, retort or silence when
              you speak while Lily is thinking or speaking; renewed speech replaces a
              pending decision and reconsiders the combined draft. Silence stops the
              current reply, keeps the pending and current phrases without a new reply,
              and returns to listening; retort replies are written by the main LLM with
              the retort prompt under &ldquo;Decision and retort prompts&rdquo;. With
              barge-in on and no Decision model selected, Lily stops speaking and treats
              what you say as a new message. Used when voice barge-in is on.
            </p>
          </div>

          <Collapsible open={promptsOpen} onOpenChange={onPromptsOpenChange}>
            <CollapsibleTrigger asChild>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="w-full justify-between"
                aria-describedby={
                  closedPromptInvalid ? "arbiter-prompts-invalid" : undefined
                }
              >
                Decision and retort prompts
                <ChevronDown
                  className={
                    promptsOpen ? "rotate-180 transition-transform" : "transition-transform"
                  }
                  aria-hidden
                />
              </Button>
            </CollapsibleTrigger>
            {closedPromptInvalid && (
              <p
                id="arbiter-prompts-invalid"
                className="mt-2 flex flex-wrap items-center gap-x-2 text-xs text-destructive"
              >
                <span>One of the custom prompts is invalid.</span>
                <button
                  type="button"
                  onClick={onReviewPrompts}
                  className="font-medium underline underline-offset-2 hover:text-primary"
                >
                  Review prompts
                </button>
              </p>
            )}
            <CollapsibleContent className="flex flex-col gap-5 pt-4">
              <div className="flex flex-col gap-2">
                <Label id="arbiter-default-prompt-label">Built-in decision prompt</Label>
                <pre
                  aria-labelledby="arbiter-default-prompt-label"
                  className="max-h-48 overflow-y-auto rounded-md border bg-muted/30 p-3 font-mono text-xs whitespace-pre-wrap text-muted-foreground"
                >
                  {arbiterDefaultPrompt ||
                    "Built-in prompt is provided by the backend."}
                </pre>
              </div>

              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between gap-4">
                  <Label htmlFor="arbiter-system-prompt">
                    Custom decision prompt (replaces built-in)
                  </Label>
                  <Button
                    type="button"
                    variant="outline"
                    size="xs"
                    onClick={onResetArbiterPrompt}
                    disabled={draft.arbiterSystemPrompt === ""}
                  >
                    Reset to default
                  </Button>
                </div>
                <Textarea
                  ref={systemPromptRef}
                  id="arbiter-system-prompt"
                  value={draft.arbiterSystemPrompt}
                  onChange={(event) =>
                    onArbiterSystemPromptChange(event.target.value)
                  }
                  placeholder="Leave empty to use the built-in prompt shown above"
                  maxLength={MAX_ARBITER_PROMPT_LENGTH}
                  rows={3}
                  aria-invalid={arbiterPromptError ? true : undefined}
                  aria-describedby={
                    arbiterPromptError
                      ? "arbiter-system-prompt-error"
                      : "arbiter-system-prompt-hint"
                  }
                />
                {arbiterPromptError ? (
                  <p id="arbiter-system-prompt-error" className="text-xs text-destructive">
                    {arbiterPromptError}
                  </p>
                ) : (
                  <p
                    id="arbiter-system-prompt-hint"
                    className="text-xs text-muted-foreground"
                  >
                    Outcome choices yield / continue / retort / silence stay fixed;
                    custom text replaces the built-in prompt. Only used when a decision
                    model is selected.
                  </p>
                )}
              </div>

              <div className="flex flex-col gap-2">
                <Label id="arbiter-retort-default-prompt-label">
                  Built-in retort prompt
                </Label>
                <pre
                  aria-labelledby="arbiter-retort-default-prompt-label"
                  className="max-h-48 overflow-y-auto rounded-md border bg-muted/30 p-3 font-mono text-xs whitespace-pre-wrap text-muted-foreground"
                >
                  {arbiterRetortDefaultPrompt ||
                    "Built-in retort prompt is provided by the backend."}
                </pre>
              </div>

              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between gap-4">
                  <Label htmlFor="arbiter-retort-prompt">
                    Custom retort prompt (appended to the main LLM system prompt for
                    retort replies)
                  </Label>
                  <Button
                    type="button"
                    variant="outline"
                    size="xs"
                    onClick={onResetArbiterRetortPrompt}
                    disabled={draft.arbiterRetortPrompt === ""}
                  >
                    Reset to default
                  </Button>
                </div>
                <Textarea
                  ref={retortPromptRef}
                  id="arbiter-retort-prompt"
                  value={draft.arbiterRetortPrompt}
                  onChange={(event) =>
                    onArbiterRetortPromptChange(event.target.value)
                  }
                  placeholder="Leave empty to use the built-in prompt shown above"
                  maxLength={MAX_ARBITER_PROMPT_LENGTH}
                  rows={3}
                  aria-invalid={arbiterRetortPromptError ? true : undefined}
                  aria-describedby={
                    arbiterRetortPromptError
                      ? "arbiter-retort-prompt-error"
                      : "arbiter-retort-prompt-hint"
                  }
                />
                {arbiterRetortPromptError ? (
                  <p id="arbiter-retort-prompt-error" className="text-xs text-destructive">
                    {arbiterRetortPromptError}
                  </p>
                ) : (
                  <p
                    id="arbiter-retort-prompt-hint"
                    className="text-xs text-muted-foreground"
                  >
                    Used only for retort replies; yield and silence outcomes use no
                    instruction and continue replies are queued. The prompt is transient
                    and is not stored in the dialogue.
                  </p>
                )}
              </div>
            </CollapsibleContent>
          </Collapsible>
        </CardContent>
      </Card>
    </>
  );
}
