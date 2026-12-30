export interface IntegrationDescriptor {
  id: string;
  name: string;
  statusLabel: string;
  connected: boolean;
  available: boolean;
  description: string;
}

export const OPENCODE_INTEGRATION: IntegrationDescriptor = {
  id: "opencode",
  name: "OpenCode",
  statusLabel: "Not connected",
  connected: false,
  available: false,
  description:
    "Not available in this build. OpenCode is planned as a future app tool with its own separate dialogue window; there is no integration backend to connect to yet.",
};

export const INTEGRATIONS: readonly IntegrationDescriptor[] = [OPENCODE_INTEGRATION];
