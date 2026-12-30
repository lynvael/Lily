import { useEffect, useId, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  CircleSlash,
  Loader2,
  RefreshCw,
  ShieldAlert,
} from "lucide-react";
import { cn } from "cn";
import { ErrorNotice } from "../../components/common/ErrorNotice";
import { Button } from "../../components/ui/button";
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "../../components/ui/card";
import { Label } from "../../components/ui/label";
import { Switch } from "../../components/ui/switch";
import type { MCPServer, MCPTool } from "../../lib/backend";
import { uiFailureFrom, type UiFailure } from "../../lib/uiFailure";
import { useMCPStore } from "../../stores/mcpStore";
import {
  MCP_PENDING,
  canConfirmMCPTrust,
  hasConnectingServers,
  mcpDescriptionRows,
  mcpStatusInfo,
  safeDisplayText,
  serverErrorText,
  type MCPDescriptionRow,
  type MCPStatusTone,
} from "../../stores/mcpState";

function StatusBadge({ status }: { status: string }) {
  const info = mcpStatusInfo(status);
  const Icon =
    status === "connected"
      ? CheckCircle2
      : status === "connecting"
        ? Loader2
        : status === "invalid" || status === "error"
          ? AlertTriangle
          : status === "untrusted"
            ? ShieldAlert
            : CircleSlash;
  const toneClasses: Record<MCPStatusTone, string> = {
    destructive: "border-destructive/40 bg-destructive/10 text-destructive",
    warning: "border-warning/40 bg-warning/10 text-warning",
    primary: "border-primary/30 bg-primary/10 text-primary",
    muted: "border-border bg-muted text-muted-foreground",
  };
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs",
        toneClasses[info.tone],
      )}
    >
      <Icon
        className={cn("size-3", status === "connecting" && "animate-spin")}
        aria-hidden
      />
      {info.label}
    </span>
  );
}

function DescriptionRows({ rows }: { rows: MCPDescriptionRow[] }) {
  if (rows.length === 0) {
    return (
      <p className="text-xs text-muted-foreground">
        No safe configuration details are available.
      </p>
    );
  }
  return (
    <dl className="grid gap-x-3 gap-y-1 text-xs sm:grid-cols-[max-content_minmax(0,1fr)]">
      {rows.map((row) => (
        <div key={row.label} className="contents">
          <dt className="text-muted-foreground">{row.label}</dt>
          <dd
            className={cn(
              "min-w-0 break-all",
              row.mono && "font-mono",
              row.value === "None" && "text-muted-foreground",
            )}
          >
            {row.value}
          </dd>
        </div>
      ))}
    </dl>
  );
}

function emptyToolsMessage(server: MCPServer): string {
  switch (server.status) {
    case "invalid":
      return "No tools: fix the configuration error first.";
    case "untrusted":
      return "Tools appear after you trust and connect this server.";
    case "disabled":
      return "Tools appear when the server is enabled and connected.";
    case "connecting":
      return "Tools appear after the server connects.";
    case "error":
      return "No tools are available until the server reconnects.";
    case "connected":
      return "This server reported no tools.";
    default:
      return "No tools are available.";
  }
}

function MCPServerCard({ server }: { server: MCPServer }) {
  const pendingMap = useMCPStore((state) => state.pending);
  const setServerEnabled = useMCPStore((state) => state.setServerEnabled);
  const confirmTrust = useMCPStore((state) => state.confirmTrust);
  const reconnect = useMCPStore((state) => state.reconnect);
  const setToolEnabled = useMCPStore((state) => state.setToolEnabled);

  const enableId = useId();
  const trustCheckId = useId();
  const [reviewedFingerprint, setReviewedFingerprint] = useState<string | null>(null);
  const [serverError, setServerError] = useState<UiFailure | null>(null);
  const [toolErrors, setToolErrors] = useState<Record<string, UiFailure>>({});

  const serverKey = MCP_PENDING.server(server.id);
  const trustKey = MCP_PENDING.trust(server.id);
  const reconnectKey = MCP_PENDING.reconnect(server.id);
  const serverTogglePending = pendingMap[serverKey] === true;
  const trustPending = pendingMap[trustKey] === true;
  const reconnectPending = pendingMap[reconnectKey] === true;

  const fingerprint = server.fingerprint ?? "";
  const reviewed = canConfirmMCPTrust(server, reviewedFingerprint);
  const rows = mcpDescriptionRows(server);
  const errorText = serverErrorText(server);
  const isUntrusted = server.status === "untrusted";
  const isStdio = server.type === "stdio" || server.description.command !== "";
  const isHTTP = server.type === "http" || server.description.url !== "";

  useEffect(() => {
    if (server.status !== "untrusted" || (reviewedFingerprint !== null && reviewedFingerprint !== fingerprint)) {
      setReviewedFingerprint(null);
    }
  }, [server.status, reviewedFingerprint, fingerprint]);

  const handleServerEnabled = async (enabled: boolean): Promise<void> => {
    setServerError(null);
    try {
      await setServerEnabled(server.id, enabled);
    } catch (caught) {
      setServerError(uiFailureFrom("mcp.toggle", caught));
    }
  };

  const handleTrust = async (): Promise<void> => {
    if (!canConfirmMCPTrust(server, reviewedFingerprint) || fingerprint === "") {
      return;
    }
    setServerError(null);
    try {
      await confirmTrust(server.id, fingerprint);
      setReviewedFingerprint(null);
    } catch (caught) {
      setServerError(uiFailureFrom("mcp.trust", caught));
    }
  };

  const handleReconnect = async (): Promise<void> => {
    setServerError(null);
    try {
      await reconnect(server.id);
    } catch (caught) {
      setServerError(uiFailureFrom("mcp.reconnect", caught));
    }
  };

  const handleToolEnabled = async (tool: MCPTool, enabled: boolean): Promise<void> => {
    setToolErrors((current) => {
      const next = { ...current };
      delete next[tool.id];
      return next;
    });
    try {
      await setToolEnabled(tool.id, enabled);
    } catch (caught) {
      setToolErrors((current) => ({
        ...current,
        [tool.id]: uiFailureFrom("mcp.tool", caught),
      }));
    }
  };

  return (
    <li className="flex flex-col gap-4 rounded-lg border p-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 flex-col gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-sm font-medium break-all">
              {safeDisplayText(server.id)}
            </span>
            {server.type !== "" && (
              <span className="rounded-full border px-2 py-0.5 font-mono text-xs text-muted-foreground">
                {safeDisplayText(server.type)}
              </span>
            )}
            <StatusBadge status={server.status} />
          </div>
          {errorText !== undefined && (
            <p className="text-xs break-words text-destructive">{errorText}</p>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-2">
          {server.status === "error" && server.trusted && (
            <Button
              type="button"
              variant="outline"
              size="xs"
              onClick={() => void handleReconnect()}
              disabled={reconnectPending}
              aria-busy={reconnectPending || undefined}
            >
              {reconnectPending ? (
                <Loader2 className="size-3 animate-spin" aria-hidden />
              ) : (
                <RefreshCw aria-hidden />
              )}
              {reconnectPending ? "Reconnecting…" : "Reconnect"}
            </Button>
          )}
          <Label htmlFor={enableId} className="text-xs text-muted-foreground">
            Enabled
          </Label>
          <Switch
            id={enableId}
            checked={server.enabled}
            onCheckedChange={(checked) => void handleServerEnabled(checked)}
            disabled={serverTogglePending}
            aria-busy={serverTogglePending || undefined}
          />
        </div>
      </div>

      {isUntrusted && (
        <div className="flex flex-col gap-3 rounded-lg border border-warning/40 bg-warning/10 p-3">
          <div className="flex items-start gap-2">
            <ShieldAlert className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden />
            <div className="flex min-w-0 flex-col gap-1">
              <h4 className="text-sm font-medium">Trust this server?</h4>
              <p className="text-xs text-muted-foreground">
                Lily has not started this server. Confirm trust only if you recognize this
                exact configuration and fingerprint.
              </p>
              {isStdio && (
                <p className="text-xs text-muted-foreground">
                  This local server runs the command above with your user permissions.
                </p>
              )}
              {isHTTP && (
                <p className="text-xs text-muted-foreground">
                  This remote server receives network requests at the URL above using the
                  configured headers.
                </p>
              )}
              <p className="text-xs text-muted-foreground">
                After you trust it, new tools it exposes are enabled automatically; review
                the tool switches after connecting.
              </p>
            </div>
          </div>

          <div className="flex flex-col gap-2 rounded-md border bg-background/70 p-3">
            <DescriptionRows rows={rows} />
            <div className="flex flex-col gap-1 border-t pt-2 text-xs">
              <span className="text-muted-foreground">Fingerprint</span>
              <code className="break-all font-mono">
                {fingerprint !== "" ? safeDisplayText(fingerprint) : "Unavailable"}
              </code>
            </div>
          </div>

          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-2">
              <input
                id={trustCheckId}
                type="checkbox"
                checked={reviewed}
                onChange={(event) =>
                  setReviewedFingerprint(event.target.checked ? fingerprint : null)
                }
                disabled={fingerprint === "" || trustPending}
                className="mt-0.5 size-4 shrink-0 accent-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50"
              />
              <label htmlFor={trustCheckId} className="text-xs">
                I reviewed this configuration and fingerprint and trust this server.
              </label>
            </div>
            <Button
              type="button"
              size="sm"
              onClick={() => void handleTrust()}
              disabled={!reviewed || trustPending}
              aria-busy={trustPending || undefined}
            >
              {trustPending && <Loader2 className="size-3.5 animate-spin" aria-hidden />}
              {trustPending ? "Trusting…" : "Trust and connect"}
            </Button>
          </div>
        </div>
      )}

      {!isUntrusted && rows.length > 0 && (
        <details className="rounded-md border bg-muted/20 p-2 text-xs">
          <summary className="w-fit cursor-pointer select-none rounded-sm text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
            Configuration and fingerprint
          </summary>
          <div className="mt-2 flex flex-col gap-2">
            <DescriptionRows rows={rows} />
            <div className="flex flex-col gap-1 border-t pt-2">
              <span className="text-muted-foreground">Fingerprint</span>
              <code className="break-all font-mono">
                {fingerprint !== "" ? safeDisplayText(fingerprint) : "Unavailable"}
              </code>
            </div>
          </div>
        </details>
      )}

      {serverError !== null && (
        <ErrorNotice
          operation={serverError.operation}
          diagnostic={serverError.diagnostic}
          onDismiss={() => setServerError(null)}
        />
      )}

      <div className="flex flex-col gap-2">
        <h4 className="text-xs font-medium tracking-wide text-muted-foreground uppercase">
          Tools
        </h4>
        {server.tools.length === 0 ? (
          <p className="text-xs text-muted-foreground">{emptyToolsMessage(server)}</p>
        ) : (
          <ul className="flex flex-col gap-2">
            {server.tools.map((tool) => {
              const toolKey = MCP_PENDING.tool(tool.id);
              const toolPending = pendingMap[toolKey] === true;
              const label =
                safeDisplayText(tool.title || tool.name) || safeDisplayText(tool.id);
              const description = tool.description
                ? safeDisplayText(tool.description)
                : "";
              const error = toolErrors[tool.id];
              return (
                <li
                  key={tool.id}
                  className="flex items-start justify-between gap-3 rounded-md border bg-muted/20 p-2.5"
                >
                  <div className="flex min-w-0 flex-1 flex-col gap-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-sm font-medium break-words">{label}</span>
                      {tool.title && tool.name && tool.title !== tool.name && (
                        <code className="font-mono text-xs text-muted-foreground">
                          {safeDisplayText(tool.name)}
                        </code>
                      )}
                      <span
                        className={cn(
                          "inline-flex items-center gap-1 text-xs",
                          tool.available ? "text-primary" : "text-muted-foreground",
                        )}
                      >
                        {tool.available ? (
                          <CheckCircle2 className="size-3" aria-hidden />
                        ) : (
                          <CircleSlash className="size-3" aria-hidden />
                        )}
                        {tool.available ? "Available" : "Not available"}
                      </span>
                    </div>
                    {description !== "" && (
                      <p className="text-xs break-words text-muted-foreground">
                        {description}
                      </p>
                    )}
                    <code className="font-mono text-[11px] break-all text-muted-foreground">
                      {safeDisplayText(tool.id)}
                    </code>
                    {error !== undefined && (
                      <ErrorNotice
                        operation={error.operation}
                        diagnostic={error.diagnostic}
                        onDismiss={() =>
                          setToolErrors((current) => {
                            const next = { ...current };
                            delete next[tool.id];
                            return next;
                          })
                        }
                      />
                    )}
                  </div>
                  <Switch
                    checked={tool.enabled}
                    onCheckedChange={(checked) => void handleToolEnabled(tool, checked)}
                    disabled={toolPending}
                    aria-busy={toolPending || undefined}
                    aria-label={`Enable tool ${label}`}
                  />
                </li>
              );
            })}
          </ul>
        )}
      </div>
    </li>
  );
}

export function ToolsSettingsSection() {
  const snapshot = useMCPStore((state) => state.snapshot);
  const loading = useMCPStore((state) => state.loading);
  const error = useMCPStore((state) => state.error);
  const pendingMap = useMCPStore((state) => state.pending);
  const load = useMCPStore((state) => state.load);
  const refresh = useMCPStore((state) => state.refresh);
  const reload = useMCPStore((state) => state.reload);
  const setGlobalEnabled = useMCPStore((state) => state.setGlobalEnabled);

  const [globalError, setGlobalError] = useState<UiFailure | null>(null);

  useEffect(() => {
    void load();
  }, [load]);

  const reloadPending = pendingMap[MCP_PENDING.reload] === true;
  const globalPending = pendingMap[MCP_PENDING.global] === true;

  const handleReload = async (): Promise<void> => {
    setGlobalError(null);
    try {
      await reload();
    } catch (caught) {
      setGlobalError(uiFailureFrom("mcp.reload", caught));
    }
  };

  const handleGlobalEnabled = async (enabled: boolean): Promise<void> => {
    setGlobalError(null);
    try {
      await setGlobalEnabled(enabled);
    } catch (caught) {
      setGlobalError(uiFailureFrom("mcp.toggle", caught));
    }
  };

  const connecting = snapshot !== null && hasConnectingServers(snapshot) && error === null;

  return (
    <Card>
      <CardHeader>
        <CardTitle>Tools</CardTitle>
        <CardDescription>
          Manage Lily's tools. Connect Model Context Protocol (MCP) servers to add
          external tools; the master switch controls all tools, including built-ins.
          Changes apply to the next reply.
        </CardDescription>
        <CardAction>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void handleReload()}
            disabled={reloadPending}
            aria-busy={reloadPending || undefined}
          >
            {reloadPending ? (
              <Loader2 className="size-3.5 animate-spin" aria-hidden />
            ) : (
              <RefreshCw aria-hidden />
            )}
            {reloadPending ? "Reloading…" : "Reload configuration"}
          </Button>
        </CardAction>
      </CardHeader>

      <CardContent className="flex flex-col gap-5">
        {!snapshot && loading && (
          <p className="flex items-center gap-2 text-sm text-muted-foreground">
            <Loader2 className="size-4 animate-spin" aria-hidden />
            Loading MCP servers…
          </p>
        )}

        {!snapshot && !loading && error !== null && (
          <ErrorNotice
            operation="mcp.load"
            diagnostic={error}
            onRetry={() => void refresh()}
            retrying={loading}
          />
        )}

        {snapshot && error !== null && (
          <ErrorNotice
            operation="mcp.load"
            diagnostic={error}
            onRetry={() => void refresh()}
            retrying={loading}
          />
        )}

        {snapshot && snapshot.reloadError && (
          <ErrorNotice operation="mcp.reload" diagnostic={snapshot.reloadError} />
        )}

        {globalError !== null && (
          <ErrorNotice
            operation={globalError.operation}
            diagnostic={globalError.diagnostic}
            onDismiss={() => setGlobalError(null)}
          />
        )}

        {snapshot !== null && (
          <>
            <div className="flex flex-col gap-1.5 rounded-lg border border-warning/40 bg-warning/10 p-3 text-xs">
              <p className="flex items-center gap-1.5 text-sm font-medium">
                <ShieldAlert className="size-4 shrink-0 text-warning" aria-hidden />
                Server permissions
              </p>
              <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
                <li>
                  MCP servers run with your user permissions: local servers run their
                  command, remote servers receive network requests.
                </li>
                <li>
                  An untrusted server does not start until you review and confirm trust
                  for the exact configuration and fingerprint shown below.
                </li>
                <li>
                  New tools exposed by a trusted server are enabled automatically; review
                  and disable tools you do not want.
                </li>
                <li>
                  Environment variable values, header values and URL query strings are
                  never shown here.
                </li>
              </ul>
            </div>

            <div className="flex items-start justify-between gap-4 rounded-lg border bg-muted/30 p-3">
              <div className="flex flex-col gap-1">
                <Label htmlFor="mcp-global-enabled">Enable all tools</Label>
                <p id="mcp-global-hint" className="text-xs text-muted-foreground">
                  Master switch for all Lily tools, including built-in tools and configured
                  MCP servers. Individual server switches keep their saved values while
                  this is off.
                </p>
              </div>
              <Switch
                id="mcp-global-enabled"
                checked={snapshot.globalEnabled}
                onCheckedChange={(checked) => void handleGlobalEnabled(checked)}
                disabled={globalPending || reloadPending}
                aria-describedby="mcp-global-hint"
                aria-busy={globalPending || undefined}
                className="mt-0.5"
              />
            </div>

            {connecting && (
              <p
                role="status"
                className="flex items-center gap-2 text-xs text-muted-foreground"
              >
                <Loader2 className="size-3.5 animate-spin" aria-hidden />
                Updating connection statuses…
              </p>
            )}

            {snapshot.servers.length === 0 ? (
              <p className="text-xs text-muted-foreground">
                No MCP servers configured. Add servers to the MCP section of config.json,
                then reload the configuration.
              </p>
            ) : (
              <ul className="flex flex-col gap-3">
                {snapshot.servers.map((server) => (
                  <MCPServerCard key={server.id} server={server} />
                ))}
              </ul>
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}
