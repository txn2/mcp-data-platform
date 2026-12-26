import { BadgeCheck, TriangleAlert } from "lucide-react";

import type { AssetRow, SharedWith } from "@/api/portal/hooks/assetList";
import type { AssetStatusValue, SharePermission } from "@/api/portal/types";
import { Hint } from "@/components/ui/hint";
import { plural } from "@/lib/values";

// What the pages about assets call things.

export const STATUS: Record<AssetStatusValue | "none", { word: string; help: string }> = {
  draft: { word: "Draft", help: "Not finished yet" },
  published: { word: "Published", help: "Finished and ready to use" },
  deprecated: { word: "Outdated", help: "Replaced by something newer" },
  none: { word: "No status", help: "No status is set" },
};

export const statusWord = (value?: string): string => (value && value in STATUS ? STATUS[value as AssetStatusValue].word : "");

/** The kind without what its file is called: "Table", not "Table (CSV)". */
export const kindWord = (label: string): string => label.replace(/ \([^)]*\)$/, "");

/** The kinds of the server, by what a filter calls them. */
export const KIND_WORD: Record<string, string> = {
  web: "Web page", app: "Interactive page", csv: "Table", book: "Excel workbook", parquet: "Data file", ndjson: "Records", doc: "Text page",
  pdf: "PDF", word: "Word document", slides: "Presentation", svg: "Drawing", picture: "Picture", chart: "Chart", diagram: "Diagram",
  board: "Whiteboard", motion: "Animation", video: "Video", audio: "Audio", json: "JSON", text: "Plain text", code: "Code", other: "Other file",
};

export const KIND_HELP: Record<string, string> = {
  web: "A report or dashboard, for example",
  app: "A page with buttons, filters or other controls",
  csv: "Rows and columns, CSV",
  doc: "Text with headings",
  parquet: "A large table, Parquet",
  ndjson: "One record per line, NDJSON",
  svg: "Drawn with lines, SVG",
  slides: "PowerPoint or OpenDocument slides",
};

const may = { viewer: "You can view", editor: "You can edit", owner: "Only you" };

function several({ people, personas }: SharedWith): string {
  return [people > 0 && plural(people, "person", "people"), personas > 0 && plural(personas, "persona")].filter(Boolean).join(" and ");
}

/** The one person or persona it is shared with, where that is all. */
function single({ people, personas, person, persona }: SharedWith, nameOf: (email: string) => string): string {
  if (person && people === 1 && personas === 0) return nameOf(person);
  return persona && personas === 1 && people === 0 ? `Persona ${persona}` : "";
}

/** Who can open a thing, in one short line: to its owner who, to others what they may do. */
export function whoOpens(row: { mine: boolean; permission: "owner" | SharePermission; shared?: SharedWith }, nameOf: (email: string) => string = (e) => e): string {
  const { shared } = row;
  if (!shared) return may[row.permission];
  if (shared.link) return "Anyone with the link";
  if (shared.signed_in) return "Everyone signed in";
  return single(shared, nameOf) || several(shared) || (row.mine ? "Only you" : "Only the owner");
}

/** The small signs after a name. Each says its word to a screen reader and when pointed at. */
export function Signs({ asset }: { asset: Pick<AssetRow, "verification" | "incomplete"> }) {
  return (
    <>
      {asset.verification && <Hint text={asset.verification.changed_since_verified ? "Verified, and changed since" : "Verified: someone checked it"}><span role="img" aria-label="Verified" className="inline-flex shrink-0"><BadgeCheck aria-hidden className="size-3.5 text-ok" /></span></Hint>}
      {asset.incomplete && <Hint text="Not complete: it was cut at the limit for exports"><span role="img" aria-label="Not complete" className="inline-flex shrink-0"><TriangleAlert aria-hidden className="size-3.5 text-warn" /></span></Hint>}
    </>
  );
}

export const quoted = (name: string) => `“${name}”`;
export const nameOrCount = (items: { name: string }[], one = "asset", many = "assets") => (items.length === 1 ? quoted(items[0]!.name) : plural(items.length, one, many));
