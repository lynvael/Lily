import { test } from "node:test";
import assert from "node:assert/strict";
import { dbfsToPercent, formatDbfs } from "../src/pages/settings/micSensitivity.ts";

test("dBFS maps to the shared -80..0 scale and clamps out-of-range values", () => {
  assert.equal(dbfsToPercent(-80), 0);
  assert.equal(dbfsToPercent(-40), 50);
  assert.equal(dbfsToPercent(0), 100);
  assert.equal(dbfsToPercent(-120), 0);
  assert.equal(dbfsToPercent(10), 100);
});

test("missing input data stays distinct from 0 dBFS", () => {
  assert.equal(formatDbfs(null), "—");
  assert.equal(formatDbfs(0), "0 dBFS");
  assert.equal(formatDbfs(-50), "-50 dBFS");
});
