import type { LanguageName } from "sugar-high";
import { SugarHigh, tokenize } from "sugar-high/core";
import { lang, languages } from "sugar-high/lang";

export type SourceTokenKind = "keyword" | "string" | "comment" | "plain";

export interface SourceToken {
  readonly kind: SourceTokenKind;
  readonly text: string;
}

const LANGUAGE_BY_EXTENSION_SUGAR_HIGH_LACKS = new Map<string, LanguageName>([
  ["mjs", "javascript"],
  ["cjs", "javascript"],
  ["mts", "typescript"],
  ["cts", "typescript"],
  ["h", "cpp"],
  ["hpp", "cpp"]
]);

const PARSE_OPTIONS = new Map(languages.map((language) => [language.id, language.config]));

export function sourceLanguage(filename: string): LanguageName | null {
  const name = filename.split(/[?#]/)[0];
  const dot = name.lastIndexOf(".");
  if (dot === -1) {
    return null;
  }
  const extension = name.slice(dot + 1).toLowerCase();
  const language = LANGUAGE_BY_EXTENSION_SUGAR_HIGH_LACKS.get(extension) ?? lang(extension);
  return language === undefined || language === "plaintext" ? null : language;
}

/**
 * Splits source lines into tokens, one list per line, losslessly: a line's
 * tokens joined back together are exactly the line. The lines are tokenised as
 * one block so a comment or template string that spans lines is understood as
 * such, and the result is plain data for the caller to render as elements —
 * never HTML, because these lines come from event payloads and are untrusted.
 */
export function tokenizeSourceLines(lines: readonly string[], language: LanguageName): SourceToken[][] {
  const result: SourceToken[][] = lines.map(() => []);
  let lineIndex = 0;

  for (const [type, text] of tokenize(lines.join("\n"), PARSE_OPTIONS.get(language))) {
    const kind = kindOf(type);
    const parts = text.split("\n");
    parts.forEach((part, partIndex) => {
      if (partIndex > 0) {
        lineIndex += 1;
      }
      if (part !== "" && lineIndex < result.length) {
        result[lineIndex].push({ kind, text: part });
      }
    });
  }

  return result;
}

function kindOf(type: number): SourceTokenKind {
  switch (SugarHigh.TokenTypes[type]) {
    case "keyword":
      return "keyword";
    case "string":
      return "string";
    case "comment":
      return "comment";
    default:
      return "plain";
  }
}
