import type { ListedAutomation } from "@/api/automations/types";

// What is known about the text that describes an automation.

/** What the server takes, and from where a description is long. */
export const MOST = 65_536;
export const LONG_TEXT = 16_384;

export const bytesOf = (text: string): number => new Blob([text]).size;

const withoutCode = (text: string) => text.replace(/```[\s\S]*?(```|$)/g, "");

export const headingsOf = (text: string): string[] => [...withoutCode(text).matchAll(/^#{1,4} (.+)$/gm)].map((m) => m[1]!.replace(/[*`]/g, "").trim());

/** Headings that nothing was written under yet. */
export function emptyHeadings(text: string): string[] {
  const lines = withoutCode(text).split("\n").filter((l) => l.trim());
  return lines.flatMap((line, i) => {
    const next = lines[i + 1];
    return /^## \S/.test(line) && (next === undefined || /^#{1,2} /.test(next)) ? [line.slice(3).trim()] : [];
  });
}

const PARTS = {
  own: ["What it makes", "What you give it", "What it needs", "If it fails", "Who to ask"],
  form: ["What happens with an answer", "What people fill in", "What it needs", "If it fails", "Who to ask"],
  library: ["What its functions do", "What they expect", "What they do not do", "Who to ask"],
};

const kindOf = ({ library, form }: Pick<ListedAutomation, "library" | "form">) => (library ? "library" : form ? "form" : "own");

/** The headings to start with. */
export const outlineOf = (a: Pick<ListedAutomation, "library" | "form">): string => PARTS[kindOf(a)].map((h) => `## ${h}\n\n\n`).join("\n");

/** What the server makes of a category. */
export const categoryOf = (text: string): string =>
  text.toLowerCase().normalize("NFD").replace(/\p{M}/gu, "").replace(/[^a-z0-9]+/g, "-").replace(/^[^a-z]+/, "").slice(0, 31).replace(/-+$/, "");
