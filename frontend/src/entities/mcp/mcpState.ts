import type { MCPServer, MCPSnapshot } from "../../shared/api/backend";

export const MCP_POLL_INTERVAL_MS = 750;

export const MCP_PENDING = {
  reload: "reload",
  global: "global",
  server: (id: string): string => `server:${id}`,
  trust: (id: string): string => `trust:${id}`,
  reconnect: (id: string): string => `reconnect:${id}`,
  tool: (toolID: string): string => `tool:${toolID}`,
} as const;

export type MCPStatusTone = "destructive" | "warning" | "muted" | "primary";

export interface MCPStatusInfo {
  label: string;
  tone: MCPStatusTone;
}

const MCP_STATUS_INFO: Record<string, MCPStatusInfo> = {
  invalid: { label: "Invalid configuration", tone: "destructive" },
  untrusted: { label: "Needs trust review", tone: "warning" },
  disabled: { label: "Disabled", tone: "muted" },
  connecting: { label: "Connecting…", tone: "muted" },
  connected: { label: "Connected", tone: "primary" },
  error: { label: "Connection failed", tone: "destructive" },
};

export function mcpStatusInfo(status: string): MCPStatusInfo {
  if (Object.prototype.hasOwnProperty.call(MCP_STATUS_INFO, status)) {
    return MCP_STATUS_INFO[status];
  }
  return { label: "Unknown status", tone: "muted" };
}

export function hasConnectingServers(snapshot: MCPSnapshot | null): boolean {
  return snapshot?.servers.some((server) => server.status === "connecting") ?? false;
}

export function shouldPollMCP(snapshot: MCPSnapshot | null, error: string | null): boolean {
  return error === null && hasConnectingServers(snapshot);
}

/** Collapses control characters and whitespace so backend text stays plain single-line text. */
export function safeDisplayText(value: string): string {
  let out = "";
  let pendingSpace = false;
  for (const char of value) {
    const code = char.codePointAt(0) ?? 0;
    const isSpace = code <= 0x20 || (code >= 0x7f && code <= 0x9f);
    if (isSpace) {
      pendingSpace = out !== "";
      continue;
    }
    if (pendingSpace) {
      out += " ";
      pendingSpace = false;
    }
    out += char;
  }
  return out;
}

/**
 * Displays a configured URL without query, fragment or credentials. The full
 * value remains part of the server configuration and its fingerprint.
 */
export function displayMCPURL(raw: string): string {
  let value = safeDisplayText(raw);
  if (value === "") {
    return "";
  }
  const hashIndex = value.indexOf("#");
  if (hashIndex >= 0) {
    value = value.slice(0, hashIndex);
  }
  const queryIndex = value.indexOf("?");
  if (queryIndex >= 0) {
    value = value.slice(0, queryIndex);
  }
  const schemeIndex = value.indexOf("://");
  if (schemeIndex >= 0) {
    const authorityStart = schemeIndex + 3;
    const pathIndex = value.indexOf("/", authorityStart);
    const authorityEnd = pathIndex >= 0 ? pathIndex : value.length;
    const authority = value.slice(authorityStart, authorityEnd);
    const atIndex = authority.lastIndexOf("@");
    if (atIndex >= 0) {
      value = `${value.slice(0, authorityStart)}${authority.slice(atIndex + 1)}${value.slice(authorityEnd)}`;
    }
  }
  return value.trim();
}

export interface MCPDescriptionRow {
  label: string;
  value: string;
  mono: boolean;
}

export function mcpDescriptionRows(server: MCPServer): MCPDescriptionRow[] {
  const description = server.description;
  const rows: MCPDescriptionRow[] = [];
  const isStdio = server.type === "stdio" || description.command !== "";
  if (isStdio) {
    const command = safeDisplayText(description.command);
    rows.push({ label: "Command", value: command || "(empty)", mono: true });
    const args = description.args.map(safeDisplayText).filter((arg) => arg !== "");
    rows.push({
      label: "Arguments",
      value: args.length > 0 ? args.join(" ") : "None",
      mono: args.length > 0,
    });
    const envKeys = description.envKeys.map(safeDisplayText).filter((key) => key !== "");
    rows.push({
      label: "Environment keys",
      value: envKeys.length > 0 ? envKeys.join(", ") : "None",
      mono: envKeys.length > 0,
    });
  }
  const isHTTP = server.type === "http" || description.url !== "";
  if (isHTTP) {
    const url = displayMCPURL(description.url);
    rows.push({ label: "URL", value: url || "(empty)", mono: true });
    const headerKeys = description.headerKeys.map(safeDisplayText).filter((key) => key !== "");
    rows.push({
      label: "Header keys",
      value: headerKeys.length > 0 ? headerKeys.join(", ") : "None",
      mono: headerKeys.length > 0,
    });
  }
  return rows;
}

export function serverErrorText(server: MCPServer): string | undefined {
  const raw = server.configError?.trim() || server.error?.trim();
  if (!raw) {
    return undefined;
  }
  return safeDisplayText(raw);
}

export function isTrustReviewed(
  reviewedFingerprint: string | null | undefined,
  shownFingerprint: string | undefined,
): boolean {
  const shown = shownFingerprint?.trim() ?? "";
  return shown !== "" && reviewedFingerprint === shown;
}

export function canConfirmMCPTrust(
  server: MCPServer,
  reviewedFingerprint: string | null | undefined,
): boolean {
  return (
    server.status === "untrusted" &&
    !server.trusted &&
    isTrustReviewed(reviewedFingerprint, server.fingerprint)
  );
}
