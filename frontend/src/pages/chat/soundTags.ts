import type { ProfilesSnapshot } from "../../shared/api/backend";

/**
 * Union of soundTags advertised by TTS engines in the profiles snapshot.
 * Empty when profiles are not loaded or no TTS engine declares tags (safe
 * degradation: nothing is hidden).
 */
export function collectSoundTags(snapshot: ProfilesSnapshot | null): string[] {
  if (!snapshot) {
    return [];
  }
  const tags: string[] = [];
  for (const engine of snapshot.engines) {
    if (engine.type !== "tts") {
      continue;
    }
    for (const tag of engine.capabilities.soundTags ?? []) {
      if (tag.trim() !== "" && !tags.includes(tag)) {
        tags.push(tag);
      }
    }
  }
  return tags;
}

export interface HideSoundTagsOptions {
  tags: string[];
  /** While true, a trailing partial tag that is a prefix of a known tag is hidden. */
  streaming: boolean;
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

/**
 * Hides known TTS sound tags (literal, case-insensitive) for display only.
 * Arbitrary brackets such as `[note]`, `[1]` or link syntax are preserved.
 *
 * Whitespace policy: when a tag is removed, runs of ASCII spaces/tabs collapse
 * to one space and leading spaces/tabs are trimmed; trailing spaces/tabs are
 * trimmed only when the removed tag (or a streaming partial tag) was at the
 * end. Newlines are never touched. While streaming, a trailing `[fragment`
 * that is a prefix of a known tag is dropped so split tags never flash.
 */
export function hideSoundTags(text: string, options: HideSoundTagsOptions): string {
  const tags = [...new Set(options.tags.map((tag) => tag.trim()).filter((tag) => tag !== ""))]
    .sort((a, b) => b.length - a.length);
  if (text === "" || tags.length === 0) {
    return text;
  }

  const lowered = tags.map((tag) => tag.toLowerCase());
  const pattern = new RegExp(tags.map(escapeRegExp).join("|"), "gi");
  let removedTag = false;
  let endsWithRemovedTag = false;

  let result = text.replace(pattern, (_match, offset: number) => {
    removedTag = true;
    if (text.slice(offset + _match.length).trim() === "") {
      endsWithRemovedTag = true;
    }
    return "";
  });

  let removedPartial = false;
  if (options.streaming) {
    const partial = /\[[A-Za-z-]*$/.exec(result);
    if (partial) {
      const fragment = partial[0].toLowerCase();
      if (lowered.some((tag) => tag.startsWith(fragment))) {
        result = result.slice(0, partial.index);
        removedPartial = true;
      }
    }
  }

  if (removedTag) {
    result = result.replace(/[ \t]{2,}/g, " ").replace(/^[ \t]+/, "");
  }
  if (endsWithRemovedTag || removedPartial) {
    result = result.replace(/[ \t]+$/, "");
  }
  return result;
}
