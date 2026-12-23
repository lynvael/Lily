import { useEffect, useMemo, useState } from "react";
import { Check, Loader2 } from "lucide-react";
import { Button } from "../../components/ui/button";
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "../../components/ui/card";
import { Input } from "../../components/ui/input";
import { Label } from "../../components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../../components/ui/select";
import { Textarea } from "../../components/ui/textarea";
import type { UpdateDefaultModelArgs } from "../../lib/backend";
import { useSettingsStore } from "../../stores/settingsStore";
import {
  buildUpdateParams,
  draftFromParams,
  draftsEqual,
  emptyParamsDraft,
  MAX_STOP_SEQUENCES,
  PARAM_FIELDS,
  validateParamsField,
  validateStop,
  type ParamsDraft,
} from "./sampling";

export function SettingsScreen() {
  const settings = useSettingsStore((state) => state.settings);
  const loading = useSettingsStore((state) => state.loading);
  const saving = useSettingsStore((state) => state.saving);
  const error = useSettingsStore((state) => state.error);
  const lastSavedAt = useSettingsStore((state) => state.lastSavedAt);
  const load = useSettingsStore((state) => state.load);
  const saveDefaultModel = useSettingsStore((state) => state.saveDefaultModel);
  const dismissError = useSettingsStore((state) => state.dismissError);

  const [llmProfileId, setLlmProfileId] = useState("");
  const [systemPrompt, setSystemPrompt] = useState("");
  const [params, setParams] = useState<ParamsDraft>(emptyParamsDraft);

  useEffect(() => {
    void load();
  }, [load]);

  // Форма синхронизируется с загруженными/сохранёнными настройками.
  useEffect(() => {
    if (!settings) {
      return;
    }
    setLlmProfileId(settings.defaultModel.llmProfileId);
    setSystemPrompt(settings.defaultModel.systemPrompt);
    setParams(draftFromParams(settings.defaultModel.params));
  }, [settings]);

  const validationErrors = useMemo(() => {
    const errors: Partial<Record<keyof ParamsDraft, string>> = {};
    for (const field of PARAM_FIELDS) {
      const message = validateParamsField(field, params[field.key]);
      if (message) {
        errors[field.key] = message;
      }
    }
    const stopMessage = validateStop(params.stop);
    if (stopMessage) {
      errors.stop = stopMessage;
    }
    return errors;
  }, [params]);

  const isValid = Object.keys(validationErrors).length === 0;

  const isDirty = useMemo(() => {
    if (!settings) {
      return false;
    }
    const saved = settings.defaultModel;
    return (
      llmProfileId !== saved.llmProfileId ||
      systemPrompt !== saved.systemPrompt ||
      !draftsEqual(params, draftFromParams(saved.params))
    );
  }, [settings, llmProfileId, systemPrompt, params]);

  const onSave = async (): Promise<void> => {
    if (!isValid || saving) {
      return;
    }
    const args: UpdateDefaultModelArgs = {
      llmProfileId,
      systemPrompt,
      params: buildUpdateParams(params),
    };
    await saveDefaultModel(args);
  };

  if (loading && !settings) {
    return (
      <div className="flex h-full items-center justify-center gap-2 text-sm text-muted-foreground">
        <Loader2 className="size-4 animate-spin" aria-hidden />
        Загрузка настроек…
      </div>
    );
  }

  if (!settings) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-3 p-8 text-center">
        <p className="text-sm text-destructive">{error ?? "Не удалось загрузить настройки."}</p>
        <Button variant="outline" size="sm" onClick={() => void load()}>
          Повторить
        </Button>
      </div>
    );
  }

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto flex w-full max-w-2xl flex-col gap-6 p-6">
        <header>
          <h1 className="text-xl font-semibold tracking-tight">Настройки</h1>
          <p className="mt-1 text-sm text-muted-foreground">
            Параметры основной модели применяются к следующему сообщению.
          </p>
        </header>

        <Card>
          <CardHeader>
            <CardTitle>Основная модель</CardTitle>
            <CardDescription>
              Профиль LLM, системный промпт и параметры генерации по умолчанию.
            </CardDescription>
          </CardHeader>

          <CardContent className="flex flex-col gap-5">
            <div className="flex flex-col gap-2">
              <Label htmlFor="llm-profile">LLM-профиль</Label>
              <Select value={llmProfileId} onValueChange={setLlmProfileId}>
                <SelectTrigger id="llm-profile" className="w-full">
                  <SelectValue placeholder="Выберите профиль" />
                </SelectTrigger>
                <SelectContent>
                  {settings.llmProfiles.map((profile) => (
                    <SelectItem key={profile.id} value={profile.id}>
                      <span className="flex items-center gap-2">
                        <span>{profile.model || profile.id}</span>
                        {profile.endpoint && (
                          <span className="text-xs text-muted-foreground">{profile.endpoint}</span>
                        )}
                      </span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {settings.llmProfiles.length === 0 && (
                <p className="text-xs text-muted-foreground">
                  Профили не настроены — добавьте их в конфиге Lily.
                </p>
              )}
            </div>

            <div className="flex flex-col gap-2">
              <Label htmlFor="system-prompt">Системный промпт</Label>
              <Textarea
                id="system-prompt"
                value={systemPrompt}
                onChange={(event) => setSystemPrompt(event.target.value)}
                placeholder="Задайте поведение Lily…"
                rows={4}
              />
            </div>

            <fieldset className="flex flex-col gap-3">
              <legend className="mb-1 text-sm font-medium">Параметры генерации</legend>
              <p className="-mt-1 text-xs text-muted-foreground">
                Пустое поле — параметр не задан (null), бэкенд применит значение по умолчанию; 0 —
                явное значение.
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
                        value={params[field.key]}
                        min={field.min}
                        max={field.max}
                        step={field.integer ? 1 : "any"}
                        onChange={(event) =>
                          setParams((draft) => ({ ...draft, [field.key]: event.target.value }))
                        }
                        aria-invalid={fieldError ? true : undefined}
                        aria-describedby={fieldError ? `${inputId}-error` : `${inputId}-hint`}
                        placeholder="—"
                      />
                      {fieldError ? (
                        <p id={`${inputId}-error`} className="text-xs text-destructive">
                          {fieldError}
                        </p>
                      ) : (
                        <p id={`${inputId}-hint`} className="text-xs text-muted-foreground">
                          {field.hint}
                        </p>
                      )}
                    </div>
                  );
                })}

                <div className="flex flex-col gap-1.5 sm:col-span-2">
                  <Label htmlFor="params-stop">Stop-последовательности</Label>
                  <Input
                    id="params-stop"
                    value={params.stop}
                    onChange={(event) => setParams((draft) => ({ ...draft, stop: event.target.value }))}
                    aria-invalid={validationErrors.stop ? true : undefined}
                    aria-describedby={validationErrors.stop ? "params-stop-error" : "params-stop-hint"}
                    placeholder="Например: STOP, END"
                  />
                  {validationErrors.stop ? (
                    <p id="params-stop-error" className="text-xs text-destructive">
                      {validationErrors.stop}
                    </p>
                  ) : (
                    <p id="params-stop-hint" className="text-xs text-muted-foreground">
                      Останов генерации по подстрокам, через запятую (не более {MAX_STOP_SEQUENCES}).
                    </p>
                  )}
                </div>
              </div>
            </fieldset>
          </CardContent>

          <CardFooter className="justify-between gap-3 border-t pt-4">
            <div className="flex min-w-0 items-center gap-2 text-sm" role="status" aria-live="polite">
              {saving ? (
                <span className="flex items-center gap-2 text-muted-foreground">
                  <Loader2 className="size-4 animate-spin" aria-hidden />
                  Сохранение…
                </span>
              ) : error ? (
                <button
                  type="button"
                  onClick={dismissError}
                  className="truncate text-left text-destructive hover:underline"
                  title={error}
                >
                  {error}
                </button>
              ) : lastSavedAt !== null && !isDirty ? (
                <span className="flex items-center gap-1.5 text-muted-foreground">
                  <Check className="size-4 text-primary" aria-hidden />
                  Сохранено
                </span>
              ) : (
                <span className="text-muted-foreground">
                  {isDirty ? "Есть несохранённые изменения" : ""}
                </span>
              )}
            </div>

            <Button onClick={() => void onSave()} disabled={!isDirty || !isValid || saving}>
              Сохранить
            </Button>
          </CardFooter>
        </Card>
      </div>
    </div>
  );
}
