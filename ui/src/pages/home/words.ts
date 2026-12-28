import { BookOpen, Boxes, FileText, Folder, FolderKanban, Globe, LayoutGrid, MessageSquareText, Table2, Zap, type LucideIcon } from "lucide-react";

import type { LibraryItem, LibraryKind } from "@/api/portal/hooks/library";
import { formatBytes } from "@/lib/format";
import { plural, sayDate, sayWhen } from "@/lib/values";
import { sayPlace } from "@/pages/resources/files/libraries";
import { bareAddress } from "@/pages/sites/words";

export const LIBRARY_ICONS: Record<LibraryKind, LucideIcon> = {
  asset: LayoutGrid, collection: Folder, view: Table2, project: FolderKanban, page: BookOpen, file: FileText,
  prompt: MessageSquareText, automation: Zap, application: Boxes, site: Globe,
};
const KINDS: Record<LibraryKind, string> = {
  asset: "Asset", collection: "Collection", view: "View", project: "Project", page: "Knowledge page", file: "File",
  prompt: "Prompt", automation: "Automation", application: "Application", site: "Site",
};

/** "changed 4 min ago", "changed December 9" */
export function sayChanged(at: string | undefined): string {
  if (!at) return "";
  const then = new Date(at);
  if (Number.isNaN(then.getTime())) return "";
  return `changed ${Date.now() - then.getTime() < 7 * 86_400_000 ? sayWhen(then) : sayDate(then)}`;
}

/** Who somebody is to the reader: "you", or a name. "" where nobody is known. */
export type Who = (email: string | undefined) => string;

const joined = (...parts: (string | undefined)[]) => parts.filter(Boolean).join(" · ");
const ownerOf = (item: LibraryItem, who: Who) => who(item.owner_email).replace(/^you$/, "Yours");

const LAST_RUN = { succeeded: "last run done", failed: "last run failed" };
const HAS: Record<string, string> = { everyone: "Everyone", shared: "Shared with you" };

function sayHas(item: LibraryItem, who: Who): string {
  if (item.available_to === "personas") return item.personas?.join(", ") ?? "";
  return HAS[item.available_to ?? ""] ?? ownerOf(item, who);
}

function sayWork({ open_items: open, late_items: late = 0 }: LibraryItem): string {
  if (open === undefined) return "";
  return joined(open ? plural(open, "open item") : "No open items", late ? `${late} late` : "");
}

const sayPlaceOf = ({ library, path, library_name }: LibraryItem) => (library === undefined ? "" : library === "shared" ? "Shared with you" : sayPlace(library, path, library_name));

/** The one or two facts about an opened item, by its kind. */
const FACTS: Record<LibraryKind, (item: LibraryItem, who: Who) => string> = {
  asset: (it, who) => joined(ownerOf(it, who), sayChanged(it.updated_at)),
  collection: (it, who) => joined(ownerOf(it, who), it.assets === undefined ? "" : plural(it.assets, "asset")),
  view: (it, who) => joined(ownerOf(it, who), "a view of Assets"),
  project: sayWork,
  page: (it, who) => (it.changed_by ? `Changed by ${who(it.changed_by)}` : ""),
  file: (it) => joined(sayPlaceOf(it), it.size_bytes === undefined ? "" : formatBytes(it.size_bytes)),
  prompt: (it, who) => joined(sayHas(it, who), it.runs === undefined ? "" : plural(it.runs, "run")),
  automation: (it, who) => joined(ownerOf(it, who), it.last_run && LAST_RUN[it.last_run]),
  application: (it, who) => (it.release && it.environment ? `${it.environment} is on release ${it.release}` : ownerOf(it, who)),
  site: (it, who) => (it.address ? bareAddress(it.address) : ownerOf(it, who)),
};

/** "Project · 14 open items · 1 late" */
export const sayOpened = (item: LibraryItem, who: Who): string => joined(KINDS[item.kind], FACTS[item.kind](item, who));

function sayAvailable(item: LibraryItem, who: Who): string {
  if (item.available_to === "shared") return "shared with you";
  if (item.available_to === "owner") return sayOwned(item, who);
  const has = item.available_to === "everyone" ? "everyone" : sayHas(item, who);
  return has && `available to ${has}`;
}

const sayOwned = (item: LibraryItem, who: Who) => ownerOf(item, who).replace(/^Yours$/, "yours");

/** Whose a starred item is, where that is not its owner. */
const WHOSE: Partial<Record<LibraryKind, (item: LibraryItem, who: Who) => string>> = {
  project: ({ lead_email, lead_persona }, who) => (lead_email || lead_persona ? `Lead: ${who(lead_email) || lead_persona}` : "No lead"),
  page: ({ changed_by }, who) => who(changed_by),
  prompt: sayAvailable,
};

/** "Asset · yours", "Project · Lead: you" */
export const sayStarred = (item: LibraryItem, who: Who): string => joined(KINDS[item.kind], (WHOSE[item.kind] ?? sayOwned)(item, who));
