export type TextSegment = { readonly kind: "text"; readonly text: string } | { readonly kind: "link"; readonly text: string; readonly href: string };

const URL_CANDIDATE = /\bhttps?:\/\/[^\s<>"'`]+/gi;
const TRAILING_PUNCTUATION = /[.,;:!?'"*]+$/;
const CLOSING_BRACKETS: Readonly<Record<string, string>> = { ")": "(", "]": "[", "}": "{" };

/**
 * Splits text into plain runs and http(s) links. Only the two web schemes are
 * linked, so a `javascript:` or `data:` URL in an event message stays text.
 */
export function linkify(text: string): TextSegment[] {
  const segments: TextSegment[] = [];
  let plainStart = 0;
  for (const match of text.matchAll(URL_CANDIDATE)) {
    const start = match.index;
    const candidate = trimUrl(match[0]);
    const href = webUrl(candidate);
    if (href === null) {
      continue;
    }
    if (start > plainStart) {
      segments.push({ kind: "text", text: text.slice(plainStart, start) });
    }
    segments.push({ kind: "link", text: candidate, href });
    plainStart = start + candidate.length;
  }
  if (plainStart < text.length) {
    segments.push({ kind: "text", text: text.slice(plainStart) });
  }
  return segments;
}

/** Drops sentence punctuation and closing brackets the URL did not open. */
function trimUrl(candidate: string): string {
  let url = candidate;
  for (;;) {
    const withoutPunctuation = url.replace(TRAILING_PUNCTUATION, "");
    const last = withoutPunctuation.at(-1) ?? "";
    const opening = CLOSING_BRACKETS[last];
    if (opening !== undefined && count(withoutPunctuation, last) > count(withoutPunctuation, opening)) {
      url = withoutPunctuation.slice(0, -1);
      continue;
    }
    return withoutPunctuation;
  }
}

function count(text: string, character: string): number {
  return text.split(character).length - 1;
}

export function webUrl(candidate: string): string | null {
  try {
    const url = new URL(candidate);
    return url.protocol === "http:" || url.protocol === "https:" ? url.href : null;
  } catch {
    return null;
  }
}
