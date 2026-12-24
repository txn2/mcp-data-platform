import { bracketMistake } from "./documentBrackets";
import { jsonMistake } from "./documentJson";
import type { SourceLanguage } from "./documentLanguage";
import { yamlMistake } from "./documentYaml";

// The first mistake in a file, said in words with its line. JSON is checked in
// full. Of the others only what is certainly wrong is named.

export interface Mistake {
  line: number;
  why: string;
}

/** A longer text is not checked while someone types in it. */
export const CHECKED_UP_TO = 300_000;

const CHECKS: Partial<Record<NonNullable<SourceLanguage["mode"]>, (text: string) => Mistake | null>> = {
  json: jsonMistake,
  yaml: yamlMistake,
  css: (text) => bracketMistake(text, "css"),
  python: (text) => bracketMistake(text, "python"),
};

function firstBadLine(text: string): Mistake | null {
  for (const [i, line] of text.split("\n").entries()) {
    const found = line.trim() ? jsonMistake(line) : null;
    if (found) return { line: i + 1, why: found.why };
  }
  return null;
}

export function findMistake(text: string, language: SourceLanguage): Mistake | null {
  if (!text.trim() || !language.mode) return null;
  if (language.byLine) return firstBadLine(text);
  return CHECKS[language.mode]?.(text) ?? null;
}

/** What the check covers, where it is not everything. */
export function checkedFor({ mode }: SourceLanguage): string {
  if (mode === "css") return "Checked for brackets and quotes only";
  if (mode === "python" || mode === "yaml") return "Checked for brackets, quotes and colons only";
  return "";
}
