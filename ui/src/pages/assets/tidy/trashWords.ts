import { File, Filter, FolderOpen, type LucideIcon } from "lucide-react";

import type { TrashKind, TrashRow } from "@/api/portal/hooks/trash";
import { contentTypeIcon } from "@/components/ContentTypeBadge";
import { fileKindName } from "@/lib/fileKindName";
import { plural } from "@/lib/values";
import { kindWord, quoted } from "../parts/words";

// What the page of Trash says of the things in it.

export const KINDS: Record<TrashKind, { word: string; many: string; path: string; back: string }> = {
  asset: { word: "Asset", many: "assets", path: "/assets", back: "Assets" },
  collection: { word: "Collection", many: "collections", path: "/collections", back: "Collections" },
  view: { word: "View", many: "views", path: "/views", back: "Views" },
  resource: { word: "File", many: "files", path: "/resources", back: "Resources" },
};

/** "Web page", "Collection", "File: Picture" */
export function kindOf(row: TrashRow): string {
  if (row.kind === "asset") return kindWord(fileKindName({ contentType: row.content_type ?? "", fileName: row.name }));
  if (row.kind === "resource") return `File: ${kindWord(fileKindName({ contentType: row.content_type ?? "", fileName: row.place?.filename ?? row.name }))}`;
  return KINDS[row.kind].word;
}

export function iconOf({ kind, content_type }: Pick<TrashRow, "kind" | "content_type">): LucideIcon {
  if (kind === "collection") return FolderOpen;
  if (kind === "view") return Filter;
  return content_type ? contentTypeIcon(content_type) : File;
}

export const sayLeft = (days: number) => (days < 1 ? "Less than a day" : plural(days, "day"));

/** "“Old photos”", or "3 items" */
export const itemsNamed = (rows: Pick<TrashRow, "name">[]) => (rows.length === 1 ? quoted(rows[0]!.name) : plural(rows.length, "item"));

const hasText = ({ kind }: TrashRow) => kind === "asset" || kind === "resource";
const sum = (numbers: (number | undefined)[]) => numbers.reduce<number>((all, n) => all + (n ?? 0), 0);

function whatGoes(rows: TrashRow[], one: boolean): string {
  const [first] = rows;
  if (!one) return "Their versions, comments and share links are also deleted.";
  return first!.versions ? `Its ${plural(first!.versions, "version")}, comments and share links are also deleted.` : "Its versions, comments and share links are also deleted.";
}

/** What is lost for good with these, in sentences. */
export function whatIsLost(rows: TrashRow[]): string[] {
  const one = rows.length === 1;
  const [held, collections] = [rows.filter(hasText), rows.filter((r) => r.kind === "collection")];
  const links = sum(rows.map((r) => r.links));
  return [
    ...(held.length ? [whatGoes(held, one)] : []),
    ...(links ? [`${plural(links, "other item links", "other items link")} to ${one ? "it" : "them"}. Those links will stop working.`] : []),
    ...(collections.length ? [`The assets that were in ${one ? "this collection" : collections.length === 1 ? quoted(collections[0]!.name) : `the ${collections.length} collections`} are not deleted.`] : []),
  ];
}
