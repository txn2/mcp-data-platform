import { BookOpen, Box, FileCode, FileUp, Folder, FolderKanban, Globe, Layers, LayoutGrid, Library, MessageSquare, Plug, SquareCheck, Webhook, type LucideIcon } from "lucide-react";
import type { AttributeKind, AttributeType, AttributeValue, AttributeView } from "@/api/portal/hooks/attributes";
import { sayDayAndYear } from "@/lib/values";

// How attributes read in the portal (#3156, #3157): the words for the kinds of
// work that hold them, a day as a person reads it, and the address of
// everything that holds the same value.

/** The types that may hold several values. */
export const SEVERAL_TYPES: AttributeType[] = ["text", "choice", "email", "phone", "link", "person"];
/** The types whose values each carry a label, such as Mobile. */
export const LABELED_TYPES: AttributeType[] = ["email", "phone", "link", "person"];
export const NUMBER_TYPES: AttributeType[] = ["whole_number", "number", "money", "duration"];

export interface KindWords {
  icon: LucideIcon;
  one: string;
  many: string;
  /** One of them as it reads in a sentence: "this resource folder". */
  noun: string;
  nouns: string;
  /** Who reads the item, and so an attribute readers see. */
  readers: string;
}

export const KINDS: Record<AttributeKind, KindWords> = {
  project: { icon: FolderKanban, one: "Project", many: "Projects", noun: "project", nouns: "projects", readers: "Project team" },
  site: { icon: Globe, one: "Site", many: "Sites", noun: "site", nouns: "sites", readers: "People the site is shared with" },
  application: { icon: Box, one: "Application", many: "Applications", noun: "application", nouns: "applications", readers: "Everyone signed in" },
  automation: { icon: FileCode, one: "Automation", many: "Automations", noun: "automation", nouns: "automations", readers: "Everyone signed in" },
  asset: { icon: LayoutGrid, one: "Asset", many: "Assets", noun: "asset", nouns: "assets", readers: "People it is shared with" },
  collection: { icon: Library, one: "Collection", many: "Collections", noun: "collection", nouns: "collections", readers: "People it is shared with" },
  resource: { icon: FileUp, one: "Resource", many: "Resources", noun: "resource", nouns: "resources", readers: "People who can open the library" },
  resource_folder: { icon: Folder, one: "Resource folder", many: "Resource folders", noun: "folder", nouns: "folders", readers: "People who can open the library" },
  knowledge_page: { icon: BookOpen, one: "Knowledge page", many: "Knowledge pages", noun: "page", nouns: "pages", readers: "People who can open the page" },
  prompt: { icon: MessageSquare, one: "Prompt", many: "Prompts", noun: "prompt", nouns: "prompts", readers: "People who can open it" },
  connection: { icon: Plug, one: "Connection", many: "Connections", noun: "connection", nouns: "connections", readers: "Administrators" },
  webhook_source: { icon: Webhook, one: "Webhook source", many: "Webhook sources", noun: "webhook source", nouns: "webhook sources", readers: "Administrators" },
  epic: { icon: Layers, one: "Epic", many: "Epics", noun: "epic", nouns: "epics", readers: "Project team" },
  work_item: { icon: SquareCheck, one: "Work item", many: "Work items", noun: "work item", nouns: "work items", readers: "Project team" },
};

/** An attribute as an address and a filter name it. */
export const attributeRef = (group: string, attribute: string) => `${group}.${attribute}`;

/** formatDay shows a date attribute, written YYYY-MM-DD, as the day it names in any time zone. */
export function formatDay(v: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(v);
  if (!m) return v;
  return sayDayAndYear(new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3])));
}

/** The types an address names by the stored value's id: what they hold is a person's details, or an address of its own. */
const BY_ID: AttributeType[] = ["email", "phone", "person", "link"];
const MAX_SEGMENT = 120;
/** How the server writes the id of a stored value. */
export const VALUE_ID = /^atv_[0-9a-z]+$/i;

/** plain reports whether a value reads as one part of an address. */
export const plain = (text: string) => !/[/\\|%]/.test(text) && !text.startsWith(".") && !VALUE_ID.test(text) && text.length <= MAX_SEGMENT;

/**
 * workPath is the page listing all work with a value, undefined for a value
 * that has none: a long text is found by its words, and a connection the
 * reader cannot see names nothing. An email, a phone number, a person and a
 * managers-only value are named by id, so none of them reaches an address.
 */
export function workPath(group: string, view: Pick<AttributeView, "key" | "type" | "visibility">, v: AttributeValue): string | undefined {
  if (v.hidden || view.type === "long_text") return undefined;
  const text = wordOf(view.type, v);
  const byID = v.by_id || view.visibility === "managers" || BY_ID.includes(view.type) || !plain(text);
  const segment = byID ? v.id : text;
  if (!segment) return undefined;
  return `/attributes/${encodeURIComponent(group)}/${encodeURIComponent(view.key)}/${encodeURIComponent(segment)}`;
}

/** wordOf is a value as an address writes it: an option by its key, so renaming the option keeps the address. */
function wordOf(type: AttributeType, v: AttributeValue): string {
  return type === "choice" && typeof v.value === "string" ? v.value : (v.text ?? "");
}

/** refusalText is a refused change or filter as a person reads it: the server's sentence, without the part written for an agent. */
export function refusalText(e: unknown, fallback: string): string {
  const said = e instanceof Error ? e.message : "";
  return said.split("; manage_project ")[0] || fallback;
}
