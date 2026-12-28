import { useMemo } from "react";
import { Button } from "../../components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "../../components/ui/card";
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
import type { ProfilesSnapshot } from "../../lib/backend";
import { useSettingsStore } from "../../stores/settingsStore";
import { ProfilesEmptyHint } from "./ProfilesEmptyHint";
import type { DraftValues, UpdateDraftField } from "./settingsDraft";

interface ModelSettingsSectionProps {
  draft: DraftValues;
  updateField: UpdateDraftField;
  onLlmProfileChange: (value: string) => void;
  onSystemPromptChange: (value: string) => void;
  contextWindow: number;
  maxTokensContextError: string | null;
  onReviewMaxTokens: () => void;
  profilesSnapshot: ProfilesSnapshot | null;
  profilesLoading: boolean;
  effectiveLlmProfileId: string;
  onOpenProfiles: () => void;
}

export function ModelSettingsSection({
  draft,
  updateField,
  onLlmProfileChange,
  onSystemPromptChange,
  contextWindow,
  maxTokensContextError,
  onReviewMaxTokens,
  profilesSnapshot,
  profilesLoading,
  effectiveLlmProfileId,
  onOpenProfiles,
}: ModelSettingsSectionProps) {
  const updatePreserveThinking = useSettingsStore(
    (state) => state.updatePreserveThinking,
  );

  const llmProfiles = useMemo(
    () => profilesSnapshot?.profiles.filter((profile) => profile.type === "llm") ?? [],
    [profilesSnapshot],
  );

  const onPreserveThinkingChange = (checked: boolean): void => {
    updateField("preserveThinking", checked);
    updatePreserveThinking(checked);
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle>Default model</CardTitle>
        <CardDescription>
          LLM profile, context window, system prompt and reasoning.
        </CardDescription>
      </CardHeader>

      <CardContent className="flex flex-col gap-5">
        <div className="flex flex-col gap-2">
          <Label htmlFor="llm-profile">LLM profile</Label>
          <Select
            value={effectiveLlmProfileId}
            onValueChange={onLlmProfileChange}
          >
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
            {maxTokensContextError && (
              <div className="flex max-w-64 flex-col items-start gap-1 text-left text-xs text-destructive sm:items-end sm:text-right">
                <p id="max-tokens-context-cue">
                  Max tokens in Advanced: {maxTokensContextError}.
                </p>
                <Button
                  type="button"
                  variant="link"
                  size="xs"
                  className="h-auto p-0 text-destructive"
                  onClick={onReviewMaxTokens}
                  aria-describedby="max-tokens-context-cue"
                >
                  Fix Max tokens in Advanced
                </Button>
              </div>
            )}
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
      </CardContent>
    </Card>
  );
}
