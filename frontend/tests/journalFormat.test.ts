import { test } from "node:test";
import assert from "node:assert/strict";
import { formatPausedStatus } from "../src/features/journal/journalFormat.ts";

test("paused status formats singular and plural buffered counts", () => {
  assert.equal(
    formatPausedStatus({ pausedRotation: false, bufferOverflow: false, bufferedCount: 1 }),
    "Paused — 1 new record",
  );
  assert.equal(
    formatPausedStatus({ pausedRotation: false, bufferOverflow: false, bufferedCount: 1284 }),
    "Paused — 1,284 new records",
  );
});

test("paused overflow uses an honest indicator without a record count", () => {
  const text = formatPausedStatus({
    pausedRotation: false,
    bufferOverflow: true,
    bufferedCount: 0,
  });

  assert.equal(text, "Paused — new records exceed the buffer; resume to reload");
  assert.equal(/\d/.test(text), false);
});

test("paused rotation takes precedence over overflow", () => {
  assert.equal(
    formatPausedStatus({
      pausedRotation: true,
      bufferOverflow: true,
      bufferedCount: 42,
    }),
    "Paused — log rotated; resume to reload",
  );
});
