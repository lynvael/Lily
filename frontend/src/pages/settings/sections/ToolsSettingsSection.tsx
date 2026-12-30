import { useEffect } from "react";
import { AlertTriangle, Loader2 } from "lucide-react";
import { ErrorNotice } from "../../../shared/ui/ErrorNotice";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "../../../shared/ui/card";
import { Label } from "../../../shared/ui/label";
import { Switch } from "../../../shared/ui/switch";
import { useToolsStore } from "../../../entities/tools";
import { BUILTIN_TOOLS } from "../builtinTools";

export function ToolsSettingsSection({ onToolsSaved }: { onToolsSaved?: () => void }) {
  const enabled = useToolsStore((state) => state.enabled);
  const loading = useToolsStore((state) => state.loading);
  const error = useToolsStore((state) => state.error);
  const pending = useToolsStore((state) => state.pending);
  const saveError = useToolsStore((state) => state.saveError);
  const load = useToolsStore((state) => state.load);
  const refresh = useToolsStore((state) => state.refresh);
  const setEnabled = useToolsStore((state) => state.setEnabled);
  const dismissSaveError = useToolsStore((state) => state.dismissSaveError);

  useEffect(() => {
    void load();
  }, [load]);

  const handleGlobalEnabled = async (next: boolean): Promise<void> => {
    try {
      await setEnabled(next);
    } catch {
      return;
    }
    try {
      onToolsSaved?.();
    } catch {
      // MCP refresh failures are tracked separately from the Tools save.
    }
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle>Tools</CardTitle>
        <CardDescription>
          Built-in tools Lily can use during replies. The master switch controls all tools,
          including built-in tools and configured MCP servers.
        </CardDescription>
      </CardHeader>

      <CardContent className="flex flex-col gap-5">
        {enabled === null && loading && (
          <p className="flex items-center gap-2 text-sm text-muted-foreground">
            <Loader2 className="size-4 animate-spin" aria-hidden />
            Loading tool settings…
          </p>
        )}

        {error !== null && (
          <ErrorNotice
            operation="tools.load"
            diagnostic={error}
            onRetry={() => void refresh()}
            retrying={loading}
          />
        )}

        {saveError !== null && (
          <ErrorNotice
            operation="tools.toggle"
            diagnostic={saveError}
            onDismiss={dismissSaveError}
          />
        )}

        <div className="flex items-start justify-between gap-4 rounded-lg border bg-muted/30 p-3">
          <div className="flex flex-col gap-1">
            <Label htmlFor="tools-global-enabled">Enable all tools</Label>
            <p id="tools-global-hint" className="text-xs text-muted-foreground">
              Master switch for all Lily tools, including built-in tools and configured
              MCP servers. Turning it off revokes tool access immediately; turning it on
              makes tools available on the next reply. Individual server switches keep
              their saved values while this is off.
            </p>
          </div>
          <Switch
            id="tools-global-enabled"
            checked={enabled === true}
            onCheckedChange={(checked) => void handleGlobalEnabled(checked)}
            disabled={enabled === null || pending}
            aria-describedby="tools-global-hint"
            aria-busy={pending || undefined}
            className="mt-0.5"
          />
        </div>

        <div className="flex flex-col gap-2">
          <h3 className="text-xs font-medium tracking-wide text-muted-foreground uppercase">
            Built-in tools
          </h3>
          <p className="text-xs text-muted-foreground">
            Built-in tools run with your user permissions and have no individual
            permission switches.
          </p>
          <ul className="flex flex-col gap-2">
            {BUILTIN_TOOLS.map((tool) => (
              <li
                key={tool.id}
                className="flex flex-col gap-1 rounded-md border bg-muted/20 p-2.5"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-medium">{tool.name}</span>
                  <code className="font-mono text-xs text-muted-foreground">
                    {tool.id}
                  </code>
                </div>
                <p className="text-xs text-muted-foreground">{tool.description}</p>
                {tool.note !== undefined && (
                  <p className="flex items-start gap-1.5 text-xs text-muted-foreground">
                    <AlertTriangle
                      className="mt-0.5 size-3 shrink-0 text-warning"
                      aria-hidden
                    />
                    {tool.note}
                  </p>
                )}
              </li>
            ))}
          </ul>
        </div>
      </CardContent>
    </Card>
  );
}
