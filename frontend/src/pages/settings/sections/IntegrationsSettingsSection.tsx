import { CircleSlash } from "lucide-react";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "../../../shared/ui/card";
import { INTEGRATIONS } from "../integrationsCatalog";

export function IntegrationsSettingsSection() {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Integrations</CardTitle>
        <CardDescription>
          Connect Lily to external apps and services. Integration controls appear only
          when the backend supports them.
        </CardDescription>
      </CardHeader>

      <CardContent>
        <ul className="flex flex-col gap-3">
          {INTEGRATIONS.map((integration) => (
            <li
              key={integration.id}
              className="flex flex-col gap-2 rounded-lg border p-4"
            >
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-sm font-medium">{integration.name}</span>
                <span className="inline-flex items-center gap-1 rounded-full border border-border bg-muted px-2 py-0.5 text-xs text-muted-foreground">
                  <CircleSlash className="size-3" aria-hidden />
                  {integration.statusLabel}
                </span>
              </div>
              <p className="text-xs text-muted-foreground">{integration.description}</p>
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  );
}
