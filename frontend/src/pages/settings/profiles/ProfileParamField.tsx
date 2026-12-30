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
import type { ParamSpec } from "../../../shared/api/backend";
import { ENUM_UNSET_VALUE, type ParamDraftValue } from "./profileParams";

export interface ProfileParamFieldProps {
  spec: ParamSpec;
  value: ParamDraftValue;
  error?: string;
  onChange: (key: string, value: ParamDraftValue) => void;
}

export function ProfileParamField({
  spec,
  value: draftValue,
  error: fieldError,
  onChange,
}: ProfileParamFieldProps) {
  const inputId = `profile-param-${spec.key}`;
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
      <div className="flex flex-col gap-1.5">
        <div className="flex items-start justify-between gap-4">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={inputId}>{label}</Label>
            {hint}
          </div>
          <Switch
            id={inputId}
            checked={draftValue === true}
            onCheckedChange={(checked) => onChange(spec.key, checked)}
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
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={inputId}>{label}</Label>
        <Select
          value={current === "" ? ENUM_UNSET_VALUE : current}
          onValueChange={(value) =>
            onChange(spec.key, value === ENUM_UNSET_VALUE ? "" : value)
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
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={inputId}>{label}</Label>
      <Input
        id={inputId}
        type={isNumber ? "number" : "text"}
        inputMode={isNumber ? (spec.kind === "integer" ? "numeric" : "decimal") : undefined}
        value={textValue}
        min={isNumber ? spec.min : undefined}
        max={isNumber ? spec.max : undefined}
        step={
          isNumber ? (spec.kind === "integer" ? spec.step ?? 1 : spec.step ?? "any") : undefined
        }
        placeholder={isNumber ? "—" : spec.help || undefined}
        autoComplete="off"
        spellCheck={false}
        onChange={(event) => onChange(spec.key, event.target.value)}
        aria-invalid={fieldError ? true : undefined}
        aria-describedby={spec.help || fieldError ? describedBy : undefined}
      />
      {error ?? hint}
    </div>
  );
}
