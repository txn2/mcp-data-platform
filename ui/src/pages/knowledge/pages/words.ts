import type { KnowledgePageRow, PageRef } from "@/api/portal/hooks/pages";
import { kindOfRef, KINDS, OTHER } from "../parts/refKinds";

// What the pages of Knowledge say in the same words.

export const TITLE_MAX = 200;
export const SUMMARY_MAX = 2_000;
export const CHANGE_MAX = 200;
export const TEXT_MAX = 1_048_576;
export const TAGS_MAX = 20;
export const TAG_MAX = 50;
/** A page can refer to so many things that somebody added. */
export const REFS_MAX = 100;

/** What wrote the pages that nobody here wrote. */
export const PORTAL = "The portal";
/** How the server names the portal, on a page that it changed itself. */
const ITSELF = "platform";

/** Who changed a page: a person by name, the vendor whose page it is, or the portal. */
export const authorOf = ({ updated_by: by, vendor }: { updated_by?: string; vendor?: string }, name?: string): string =>
  by?.startsWith("catalog:") ? (vendor ?? "The vendor") : name || (by === ITSELF ? "" : by) || PORTAL;

const FROM: Record<string, string> = { here: "Your organization", project: "A project", builtin: "Built-in" };

export const FROM_HELP: Record<string, string> = {
  here: "Pages created in your organization",
  project: "Pages of the projects you are in",
  builtin: "Documentation included with the portal",
};

export const vendorHelp = (vendor: string) => `Visible only to people who can use ${vendor}`;

/** "Your organization", "Built-in", or who made the API it comes with. */
export const sayFrom = (from: string, vendor?: string) => FROM[from] ?? vendor ?? "An API";

/** What a value of the filter is called, where the server does not say. */
export const saysOf = (from: string) => (from.startsWith("vendor:") ? undefined : sayFrom(from));

/** The same for a row, which names its project. */
export const fromOf = (row: Pick<KnowledgePageRow, "from" | "vendor" | "project">) => (row.from === "project" ? (row.project?.name ?? FROM.project!) : sayFrom(row.from, row.vendor));

const SHORT = 60;
export const short = (title: string) => (title.length > SHORT ? `${title.slice(0, SHORT - 2).replace(/\s+\S*$/, "")}…` : title);
export const quoted = (title: string) => `“${short(title)}”`;

/** What a page refers to, one kind after the other. */
export function byKind(refs: PageRef[]): { kind: string; label: string; refs: PageRef[] }[] {
  const kinds = [...new Set(refs.map((r) => kindOfRef(r.urn)))].sort((a, b) => ORDER.indexOf(a) - ORDER.indexOf(b));
  return kinds.map((kind) => ({ kind, label: (KINDS[kind] ?? OTHER).many, refs: refs.filter((r) => kindOfRef(r.urn) === kind) }));
}

const ORDER = Object.keys(KINDS);
