import { formatForEditor } from "@/lib/sourceFormat";
import type { SourceLanguage } from "./documentLanguage";

/** Spaces at the ends of lines and tabs at their start, except inside a text
 * that runs over several lines, where they are part of the text. */
function tidyPython(text: string): string {
  // A text in triple quotes, or a stretch of anything else.
  const parts = text.split(/("""(?:\\[\s\S]|(?!""")[^\\])*"""|'''(?:\\[\s\S]|(?!''')[^\\])*'''|#[^\n]*|"(?:\\[\s\S]|[^"\\\n])*"|'(?:\\[\s\S]|[^'\\\n])*')/);
  return parts
    .map((part, i) => {
      const next = parts[i + 1];
      if (i % 2) return part.startsWith("#") ? part.trimEnd() : part;
      const ended = next === undefined || next === "" ? part.replace(/[ \t]+$/, "") : part;
      return ended.replace(/[ \t]+(?=\n)/g, "").replace(/(^|\n)([ \t]+)/g, (whole, start: string, indent: string, at: number) =>
        start === "" && (at > 0 || i > 0) ? whole : start + indent.replace(/\t/g, "    "));
    })
    .join("");
}

async function tidyCss(text: string): Promise<string> {
  const [{ format }, postcss] = await Promise.all([import("prettier/standalone"), import("prettier/plugins/postcss")]);
  return format(text, { parser: "css", plugins: [postcss.default ?? postcss] });
}

/** Fixes spacing and indents. Fails, with what is wrong, when it cannot. */
export async function tidy(text: string, how: NonNullable<SourceLanguage["tidy"]>): Promise<string> {
  if (how === "python") return tidyPython(text);
  if (how === "css") return tidyCss(text);
  return formatForEditor(text, how);
}
