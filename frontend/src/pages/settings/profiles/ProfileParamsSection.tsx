import type { ParamSpec } from "../../../shared/api/backend";
import { ProfileParamField } from "./ProfileParamField";
import type { ParamDraftValue, ProfileParamsDraft } from "./profileParams";

export interface ProfileParamsSectionProps {
  specs: ParamSpec[];
  params: ProfileParamsDraft;
  errors: Record<string, string>;
  onParamChange: (key: string, value: ParamDraftValue) => void;
}

export function ProfileParamsSection({
  specs,
  params,
  errors,
  onParamChange,
}: ProfileParamsSectionProps) {
  if (specs.length === 0) {
    return null;
  }

  return (
    <fieldset className="flex flex-col gap-3">
      <legend className="mb-1 text-sm font-medium">Engine parameters</legend>
      <p className="-mt-1 text-xs text-muted-foreground">
        Defaults are filled in from the engine schema; the backend validates the final values.
      </p>
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        {specs.map((spec) => (
          <ProfileParamField
            key={spec.key}
            spec={spec}
            value={params[spec.key]}
            error={errors[spec.key]}
            onChange={onParamChange}
          />
        ))}
      </div>
    </fieldset>
  );
}
