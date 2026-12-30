import { test } from "node:test";
import assert from "node:assert/strict";
import type { MCPServer, MCPSnapshot } from "../src/shared/api/backend.ts";
import {
  MCP_PENDING,
  canConfirmMCPTrust,
  displayMCPURL,
  hasConnectingServers,
  isTrustReviewed,
  mcpDescriptionRows,
  mcpStatusInfo,
  safeDisplayText,
  serverErrorText,
  shouldPollMCP,
} from "../src/entities/mcp/mcpState.ts";

function makeServer(overrides: Partial<MCPServer> = {}): MCPServer {
  return {
    id: "notes",
    type: "stdio",
    status: "untrusted",
    enabled: true,
    trusted: false,
    active: false,
    fingerprint: "fp-notes-1",
    description: {
      command: "npx",
      args: ["-y", "@example/notes-mcp"],
      envKeys: ["NOTES_API_TOKEN"],
      url: "",
      headerKeys: [],
    },
    tools: [],
    ...overrides,
  };
}

function makeSnapshot(servers: MCPServer[]): MCPSnapshot {
  return { globalEnabled: true, servers };
}

test("mcpStatusInfo maps every known status and falls back for unknown values", () => {
  assert.deepEqual(mcpStatusInfo("invalid"), {
    label: "Invalid configuration",
    tone: "destructive",
  });
  assert.deepEqual(mcpStatusInfo("untrusted"), {
    label: "Needs trust review",
    tone: "warning",
  });
  assert.deepEqual(mcpStatusInfo("disabled"), { label: "Disabled", tone: "muted" });
  assert.deepEqual(mcpStatusInfo("connecting"), {
    label: "Connecting…",
    tone: "muted",
  });
  assert.deepEqual(mcpStatusInfo("connected"), { label: "Connected", tone: "primary" });
  assert.deepEqual(mcpStatusInfo("error"), {
    label: "Connection failed",
    tone: "destructive",
  });
  assert.deepEqual(mcpStatusInfo("future-status"), {
    label: "Unknown status",
    tone: "muted",
  });
  assert.deepEqual(mcpStatusInfo("constructor"), {
    label: "Unknown status",
    tone: "muted",
  });
});

test("polling is needed only while a server is connecting and no error is shown", () => {
  const connecting = makeSnapshot([
    makeServer({ id: "a", status: "connected" }),
    makeServer({ id: "b", status: "connecting" }),
  ]);
  const idle = makeSnapshot([makeServer({ status: "connected" })]);

  assert.equal(hasConnectingServers(connecting), true);
  assert.equal(hasConnectingServers(idle), false);
  assert.equal(hasConnectingServers(null), false);
  assert.equal(shouldPollMCP(connecting, null), true);
  assert.equal(shouldPollMCP(connecting, "load failed"), false);
  assert.equal(shouldPollMCP(idle, null), false);
});

test("MCP pending keys stay distinct per action and target", () => {
  assert.equal(MCP_PENDING.reload, "reload");
  assert.equal(MCP_PENDING.global, "global");
  assert.equal(MCP_PENDING.server("a"), "server:a");
  assert.equal(MCP_PENDING.trust("a"), "trust:a");
  assert.equal(MCP_PENDING.reconnect("a"), "reconnect:a");
  assert.equal(MCP_PENDING.tool("tool-1"), "tool:tool-1");
  assert.notEqual(MCP_PENDING.server("a"), MCP_PENDING.server("b"));
});

test("displayMCPURL strips query, fragment and credentials from shown URLs", () => {
  assert.equal(
    displayMCPURL("https://user:secret@example.test:8443/mcp?token=hidden#part"),
    "https://example.test:8443/mcp",
  );
  assert.equal(
    displayMCPURL("https://example.test/mcp?api_key=hidden"),
    "https://example.test/mcp",
  );
  assert.equal(
    displayMCPURL("https://example.test/path#fragment?query"),
    "https://example.test/path",
  );
  assert.equal(
    displayMCPURL("http://[::1]:8080/mcp?x=1"),
    "http://[::1]:8080/mcp",
  );
  assert.equal(displayMCPURL("example.test/path?token=hidden#x"), "example.test/path");
  assert.equal(displayMCPURL("https://example.test\n/mcp"), "https://example.test /mcp");
  assert.equal(displayMCPURL("  "), "");
});

test("description rows expose only env/header key names and a sanitized URL", () => {
  const stdioRows = mcpDescriptionRows(makeServer());
  assert.deepEqual(stdioRows, [
    { label: "Command", value: "npx", mono: true },
    { label: "Arguments", value: "-y @example/notes-mcp", mono: true },
    { label: "Environment keys", value: "NOTES_API_TOKEN", mono: true },
  ]);

  const httpRows = mcpDescriptionRows(
    makeServer({
      id: "remote",
      type: "http",
      description: {
        command: "",
        args: [],
        envKeys: ["SHOULD_NOT_SHOW_WITHOUT_COMMAND?"],
        url: "https://user:pw@mcp.example.test/mcp?token=hidden#frag",
        headerKeys: ["Authorization", "X-Api-Key"],
      },
    }),
  );
  assert.deepEqual(httpRows, [
    { label: "URL", value: "https://mcp.example.test/mcp", mono: true },
    {
      label: "Header keys",
      value: "Authorization, X-Api-Key",
      mono: true,
    },
  ]);
  const rendered = JSON.stringify(httpRows);
  assert.ok(!rendered.includes("hidden"));
  assert.ok(!rendered.includes("pw"));

  const stdioWithoutArgs = mcpDescriptionRows(
    makeServer({
      description: {
        command: "node",
        args: [],
        envKeys: [],
        url: "",
        headerKeys: [],
      },
    }),
  );
  assert.deepEqual(stdioWithoutArgs, [
    { label: "Command", value: "node", mono: true },
    { label: "Arguments", value: "None", mono: false },
    { label: "Environment keys", value: "None", mono: false },
  ]);

  assert.deepEqual(mcpDescriptionRows(makeServer({ type: "", description: {
    command: "",
    args: [],
    envKeys: [],
    url: "",
    headerKeys: [],
  } })), []);
});

test("serverErrorText prefers configError, collapses control text and omits empty errors", () => {
  assert.equal(
    serverErrorText(
      makeServer({
        status: "invalid",
        configError: 'config: bad\n\t"url"',
        error: "duplicate",
      }),
    ),
    'config: bad "url"',
  );
  assert.equal(serverErrorText(makeServer({ error: "mcp:\u0000 failed" })), "mcp: failed");
  assert.equal(serverErrorText(makeServer({ error: "  " })), undefined);
  assert.equal(safeDisplayText(" a\t\n b\u0007 "), "a b");
});

test("trust confirmation requires the exact shown fingerprint and an untrusted server", () => {
  const server = makeServer();
  assert.equal(isTrustReviewed(undefined, "fp-notes-1"), false);
  assert.equal(isTrustReviewed("", "fp-notes-1"), false);
  assert.equal(isTrustReviewed("fp-old", "fp-notes-1"), false);
  assert.equal(isTrustReviewed("fp-notes-1", "fp-notes-1"), true);
  assert.equal(isTrustReviewed("fp-notes-1", ""), false);

  assert.equal(canConfirmMCPTrust(server, "fp-notes-1"), true);
  assert.equal(canConfirmMCPTrust(server, "fp-old"), false);
  assert.equal(canConfirmMCPTrust(makeServer({ fingerprint: undefined }), ""), false);
  assert.equal(
    canConfirmMCPTrust(makeServer({ status: "disabled", trusted: true }), "fp-notes-1"),
    false,
  );
  assert.equal(canConfirmMCPTrust(makeServer({ status: "connected" }), "fp-notes-1"), false);
  assert.equal(
    canConfirmMCPTrust(makeServer({ status: "untrusted", trusted: true }), "fp-notes-1"),
    false,
  );
});
