import { test } from "node:test";
import assert from "node:assert/strict";
import {
  createBannerTracking,
  isBannerOwnedBy,
  trackBanner,
} from "../src/stores/bannerError.ts";

test("tracks an owner only while its failure is the current banner", () => {
  let tracking = createBannerTracking();
  assert.equal(isBannerOwnedBy(tracking, "history"), false);

  tracking = trackBanner(tracking, true, "history");
  assert.equal(isBannerOwnedBy(tracking, "history"), true);
  assert.equal(isBannerOwnedBy(tracking, "conversation-list"), false);

  tracking = trackBanner(tracking, false, "history");
  assert.equal(isBannerOwnedBy(tracking, "history"), false);
});

test("a newer unrelated banner is never owned by the previous failure source", () => {
  let tracking = trackBanner(createBannerTracking(), true, "history");
  tracking = trackBanner(tracking, true);
  assert.equal(isBannerOwnedBy(tracking, "history"), false);

  let history = trackBanner(createBannerTracking(), true, "history");
  history = trackBanner(history, true, "conversation-list");
  assert.equal(isBannerOwnedBy(history, "history"), false);
  assert.equal(isBannerOwnedBy(history, "conversation-list"), true);
});

test("each banner write advances the sequence", () => {
  let tracking = createBannerTracking();
  tracking = trackBanner(tracking, true, "history");
  assert.equal(tracking.seq, 1);
  assert.deepEqual(tracking.owner, { owner: "history", seq: 1 });

  tracking = trackBanner(tracking, true, "history");
  assert.equal(tracking.seq, 2);
  assert.deepEqual(tracking.owner, { owner: "history", seq: 2 });
  assert.equal(isBannerOwnedBy(tracking, "history"), true);
});
