import type { ProfilesSnapshot, SecretStatus } from "../../lib/backend";

export function resolveSecretStatus(
  snapshot: ProfilesSnapshot | null,
  secretStatuses: Record<string, SecretStatus>,
  ref: string,
): SecretStatus {
  const trimmed = ref.trim();
  const profiles = snapshot?.profiles ?? [];
  const keyringAvailable =
    profiles.length > 0 ? profiles.every((profile) => profile.keyringAvailable) : true;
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
      keyringAvailable: owner.keyringAvailable,
    };
  }
  const known = secretStatuses[trimmed];
  if (known) {
    return { ...known, ref: trimmed };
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
