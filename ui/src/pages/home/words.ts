import { Folder, LayoutGrid, Table2, type LucideIcon } from "lucide-react";

import type { LibraryItem, LibraryKind } from "@/api/portal/hooks/library";
import { plural, sayDate, sayWhen } from "@/lib/values";

export const LIBRARY_ICONS: Record<LibraryKind, LucideIcon> = { asset: LayoutGrid, collection: Folder, view: Table2 };
const KINDS: Record<LibraryKind, string> = { asset: "Asset", collection: "Collection", view: "View" };

/** "changed 4 min ago", "changed December 9" */
export function sayChanged(at: string | undefined): string {
  if (!at) return "";
  const then = new Date(at);
  if (Number.isNaN(then.getTime())) return "";
  return `changed ${Date.now() - then.getTime() < 7 * 86_400_000 ? sayWhen(then) : sayDate(then)}`;
}

/** Whose an opened item is, and what there is to know about it. */
export function sayOpened(item: LibraryItem, owner: string): string {
  const about = { asset: sayChanged(item.updated_at), collection: item.assets === undefined ? "" : plural(item.assets, "asset"), view: "a view of Assets" }[item.kind];
  return [owner, about].filter(Boolean).join(" · ");
}

export const sayStarred = (item: LibraryItem, owner: string): string => [KINDS[item.kind], owner === "Yours" ? "yours" : owner].filter(Boolean).join(" · ");
