import { isSafeHref } from "../../../shared/lib/openExternal";

/** react-markdown `urlTransform`: allow http(s)/mailto, blank everything else. */
export function markdownUrlTransform(url: string): string {
  return isSafeHref(url) ? url.trim() : "";
}

/** Language tag from a `language-*` class (highlight.js / Markdown fences). */
export function languageFromClassName(className?: string): string | null {
  if (!className) {
    return null;
  }
  for (const token of className.split(/\s+/)) {
    if (token.startsWith("language-") && token.length > "language-".length) {
      return token.slice("language-".length);
    }
  }
  return null;
}

interface OpenFence {
  char: "`" | "~";
  length: number;
}

/**
 * Closes an unclosed fenced code block while streaming so the partial message
 * renders as a code block instead of swallowing the rest of the reply.
 */
export function closeOpenFence(source: string): string {
  if (source === "") {
    return source;
  }
  const lines = source.split("\n");
  let open: OpenFence | null = null;
  for (const raw of lines) {
    const line = raw.endsWith("\r") ? raw.slice(0, -1) : raw;
    if (open === null) {
      const match = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(line);
      if (!match) {
        continue;
      }
      const fence = match[1];
      // CommonMark: a backtick fence's info string cannot contain backticks.
      if (fence[0] === "`" && match[2].includes("`")) {
        continue;
      }
      open = { char: fence[0] as "`" | "~", length: fence.length };
      continue;
    }
    const close = /^ {0,3}(`{3,}|~{3,})[ \t]*$/.exec(line);
    if (close && close[1][0] === open.char && close[1].length >= open.length) {
      open = null;
    }
  }
  if (open === null) {
    return source;
  }

  const lastRaw = lines[lines.length - 1];
  if (!lastRaw.endsWith("\r")) {
    // A trailing partial closing fence can be completed instead of adding a line.
    const partial = /^ {0,3}(`+|~+)$/.exec(lastRaw);
    if (partial && partial[1][0] === open.char && partial[1].length < open.length) {
      return source + open.char.repeat(open.length - partial[1].length);
    }
  }
  const fence = open.char.repeat(open.length);
  return source.endsWith("\n") ? source + fence : `${source}\n${fence}`;
}
