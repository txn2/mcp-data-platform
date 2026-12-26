import { writeOf, type PageWrite } from "@/api/portal/hooks/pages";
import type { KnowledgePage } from "@/api/portal/types";
import type { Based } from "../parts/Writing";
import { TAGS_MAX } from "./words";

/** A page as the editor holds it. A type and not an interface, as the shared editor compares its parts. */
export type Written = { text: string; title: string; summary: string; tags: string[]; note: string };

export const basedOnPage = (page: KnowledgePage): Based<Written> => {
  const { body, ...rest } = writeOf(page);
  return { value: { ...rest, text: body, note: "" }, versions: { page: String(page.current_version) } };
};

export const toWrite = (v: Written): PageWrite & { change_summary?: string } => ({ title: v.title.trim(), summary: v.summary.trim(), body: v.text, tags: v.tags, ...(v.note.trim() && { change_summary: v.note.trim() }) });

/** A new text at the end of a page that says nearly the same, with its summary above it. */
export const added = (into: KnowledgePage, mine: Written): Written => ({
  ...basedOnPage(into).value,
  text: [into.body.trimEnd(), mine.summary.trim(), mine.text.trim()].filter(Boolean).join("\n\n"),
  tags: [...new Set([...(into.tags ?? []), ...mine.tags])].slice(0, TAGS_MAX),
});
