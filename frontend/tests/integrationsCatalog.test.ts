import { test } from "node:test";
import assert from "node:assert/strict";
import {
  INTEGRATIONS,
  OPENCODE_INTEGRATION,
} from "../src/pages/settings/integrationsCatalog.ts";

test("integrations catalog keeps OpenCode not connected and unavailable", () => {
  assert.equal(OPENCODE_INTEGRATION.id, "opencode");
  assert.equal(OPENCODE_INTEGRATION.name, "OpenCode");
  assert.equal(OPENCODE_INTEGRATION.connected, false);
  assert.equal(OPENCODE_INTEGRATION.available, false);
  assert.equal(OPENCODE_INTEGRATION.statusLabel, "Not connected");
  assert.match(OPENCODE_INTEGRATION.description, /Not available/);
  assert.deepEqual(INTEGRATIONS, [OPENCODE_INTEGRATION]);
});
