export type BannerOwner = "history" | "conversation-list";

export interface BannerIdentity {
  owner: BannerOwner;
  seq: number;
}

export interface BannerTracking {
  seq: number;
  owner: BannerIdentity | null;
}

export function createBannerTracking(): BannerTracking {
  return { seq: 0, owner: null };
}

/** Advances the banner sequence and remembers which reload owns the failure. */
export function trackBanner(
  tracking: BannerTracking,
  failurePresent: boolean,
  owner?: BannerOwner,
): BannerTracking {
  const seq = tracking.seq + 1;
  return {
    seq,
    owner: failurePresent && owner !== undefined ? { owner, seq } : null,
  };
}

/** True only while the current banner is still the failure written by this owner. */
export function isBannerOwnedBy(
  tracking: BannerTracking,
  owner: BannerOwner,
): boolean {
  return (
    tracking.owner !== null &&
    tracking.owner.owner === owner &&
    tracking.owner.seq === tracking.seq
  );
}
