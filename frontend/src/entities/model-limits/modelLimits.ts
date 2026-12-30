import { z } from "zod/mini";
import type { ProfilesSnapshot } from "../../shared/api/backend";
import { DEFAULT_MAX_TOKENS } from "../../shared/api/defaults.ts";

export const MAX_TOKENS_MIN = 1;

export function maxTokensOrDefault(maxTokens: number | null | undefined): number {
  return maxTokens ?? DEFAULT_MAX_TOKENS;
}

export function maxTokensContextWindowLimit(contextWindow: number): number {
  return Math.floor(contextWindow / 4);
}

const maxTokensNumberSchema = z
  .number({ error: "Enter a number" })
  .check(
    z.refine(Number.isInteger, "Whole number required"),
    z.refine(Number.isSafeInteger, "Number is too large"),
    z.minimum(MAX_TOKENS_MIN, `Minimum ${MAX_TOKENS_MIN}`),
  );

function maxTokensNumberError(value: number): string | null {
  const result = maxTokensNumberSchema.safeParse(value);
  if (result.success) {
    return null;
  }
  return result.error.issues[0]?.message ?? "Enter a number";
}

export function maxTokensInputError(raw: string): string | null {
  if (raw.trim() === "") {
    return null;
  }
  return maxTokensNumberError(Number(raw));
}

function maxTokensContextWindowValueError(
  effective: number,
  contextWindow: number,
): string | null {
  const limit = maxTokensContextWindowLimit(contextWindow);
  return effective > limit
    ? `At most ${limit} (a quarter of the ${contextWindow}-token context window)`
    : null;
}

export function maxTokensContextWindowError(
  raw: string,
  contextWindow: number,
): string | null {
  if (contextWindow <= 0) {
    return null;
  }
  const effective = raw.trim() === "" ? DEFAULT_MAX_TOKENS : Number(raw);
  return maxTokensContextWindowValueError(effective, contextWindow);
}

export function maxTokensValueError(
  maxTokens: number | null | undefined,
  contextWindow: number,
): string | null {
  if (contextWindow <= 0) {
    return null;
  }
  if (maxTokens !== null && maxTokens !== undefined) {
    const error = maxTokensNumberError(maxTokens);
    if (error !== null) {
      return error;
    }
  }
  return maxTokensContextWindowValueError(maxTokensOrDefault(maxTokens), contextWindow);
}

export function contextWindowFor(
  snapshot: ProfilesSnapshot | null,
  profileId: string,
): number {
  const profile = snapshot?.profiles.find(
    (item) => item.type === "llm" && item.id === profileId,
  );
  const raw = profile?.params?.context_window;
  return typeof raw === "number" && Number.isFinite(raw) && raw > 0 ? Math.floor(raw) : 0;
}
