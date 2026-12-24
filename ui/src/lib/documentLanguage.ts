import { familyLabel, resolveRenderer, type CodeLanguage } from "@/components/renderers/registry";
import { CT } from "@/lib/contentType";
import { formatParserFor, type FormatParser } from "@/lib/sourceFormat";

export type SourceMode = CodeLanguage | "css";

export interface SourceLanguage {
  /** "Python" */
  name: string;
  mode?: SourceMode;
  /** One document on each line. */
  byLine: boolean;
  /** How it is tidied, where it can be. */
  tidy?: FormatParser | "css" | "python";
}

const NAMES: Partial<Record<SourceMode, string>> = { python: "Python", sql: "SQL", javascript: "JavaScript", css: "CSS" };

/** What a file is written in. A style sheet is known by its name or its type. */
export function sourceLanguage(contentType: string, fileName?: string): SourceLanguage {
  if (/\.css$/i.test(fileName ?? "") || /^text\/css\b/i.test(contentType)) return { name: "CSS", mode: "css", byLine: false, tidy: "css" };
  const { contentType: type, language } = resolveRenderer({ contentType, fileName });
  return {
    name: (type !== CT.jsx && language && NAMES[language]) || familyLabel(type),
    mode: language,
    byLine: type === CT.ndjson,
    tidy: language === "python" ? "python" : formatParserFor(contentType, fileName),
  };
}
