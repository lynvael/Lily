import type { ProfilesSnapshot, SecretStatus } from "../../../shared/api/backend";

/** Mirrors the backend profile id rule. */
export const PROFILE_ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/;

/** Returns a user-facing error for an invalid profile id, or null when valid. */
export function validateProfileId(id: string): string | null {
  const trimmed = id.trim();
  if (trimmed === "") {
    return "Profile ID is required.";
  }
  if (!PROFILE_ID_PATTERN.test(trimmed)) {
    return "Profile ID must be 1–64 characters: letters, digits, '-' or '_', starting with a letter or digit.";
  }
  return null;
}

/** Derives the read-only key name for a profile: LILY_<TYPE>_<ID>. */
export function deriveSecretRef(type: string, id: string): string {
  const kindPart = type.trim().toUpperCase();
  const idPart = id.trim().toUpperCase().replace(/-/g, "_");
  if (kindPart === "" || idPart === "") {
    return "";
  }
  return `LILY_${kindPart}_${idPart}`;
}

export function resolveSecretStatus(
  snapshot: ProfilesSnapshot | null,
  secretStatuses: Record<string, SecretStatus>,
  ref: string,
): SecretStatus {
  const trimmed = ref.trim();
  const profiles = snapshot?.profiles ?? [];
  // Snapshot-level probe is authoritative; without it, aggregate over profiles.
  const snapshotKeyring =
    typeof snapshot?.keyringAvailable === "boolean" ? snapshot.keyringAvailable : null;
  const secretProfiles = profiles.filter((profile) => profile.secretRef.trim() !== "");
  const keyringAvailable =
    snapshotKeyring ??
    (secretProfiles.length > 0 &&
      secretProfiles.every((profile) => profile.keyringAvailable));
  if (!trimmed) {
    return {
      ref: "",
      hasSecret: false,
      source: "none",
      keyringStored: false,
      keyringAvailable,
    };
  }
  const owner = profiles.find((profile) => profile.secretRef.trim() === trimmed);
  if (owner) {
    return {
      ref: trimmed,
      hasSecret: owner.hasSecret,
      source: owner.secretSource,
      keyringStored: owner.keyringStored,
      keyringAvailable: snapshotKeyring ?? owner.keyringAvailable,
    };
  }
  const known = secretStatuses[trimmed];
  if (known) {
    return {
      ...known,
      ref: trimmed,
      keyringAvailable: snapshotKeyring ?? known.keyringAvailable,
    };
  }
  return {
    ref: trimmed,
    hasSecret: false,
    source: "none",
    keyringStored: false,
    keyringAvailable,
  };
}

export function isExternalSecretSource(source: string): boolean {
  return source === "env" || source === "dotenv";
}

export function secretSourceLabel(source: string): string {
  switch (source) {
    case "env":
      return "From environment";
    case "dotenv":
      return "From .env";
    case "keyring":
      return "Stored in keyring";
    case "none":
      return "Not set";
    default:
      return source || "Not set";
  }
}

export function secretSourceShort(source: string): string {
  switch (source) {
    case "env":
      return "env";
    case "dotenv":
      return ".env";
    case "keyring":
      return "keyring";
    case "none":
      return "none";
    default:
      return source || "none";
  }
}
