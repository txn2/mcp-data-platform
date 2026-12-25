import { TriangleAlert } from "lucide-react";

import type { AssetRow } from "@/api/portal/hooks/assetList";
import type { AssetStatusValue } from "@/api/portal/types";
import { Badge } from "@/components/ui/badge";
import type { ListColumn } from "@/components/ui/list";
import type { FilterChoice, ListFilter } from "@/components/ui/list-filters";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { sayWhen } from "@/lib/values";
import { KIND_HELP, kindWord, STATUS, statusWord, whoOpens } from "../parts/words";

const Quiet = ({ children = "None" }: { children?: string }) => <span className="text-muted-foreground">{children}</span>;
const named = (list: { name: string }[] = []) => list.map((x) => x.name).join(", ");

/** The first two tags, and how many more there are. */
export function TagChips({ tags }: { tags: string[] }) {
  if (tags.length === 0) return <Quiet />;
  return (
    <span className="flex min-w-0 items-center gap-1" title={tags.join(", ")}>
      {tags.slice(0, 2).map((t) => <Badge key={t} variant="secondary" className="min-w-0 shrink truncate px-1.5"><span className="truncate">{t}</span></Badge>)}
      {tags.length > 2 && <span className="text-xs text-muted-foreground">+{tags.length - 2}<span className="sr-only"> more</span></span>}
    </span>
  );
}

const day = (at?: string) => (at ? sayWhen(new Date(at)) : "");
const orNone = (text: string) => (text ? text : <Quiet />);

export type NameOf = (email: string) => string;

/** What the lists of assets say of each. */
export const assetColumns = (nameOf: NameOf): Record<string, ListColumn<AssetRow>> => ({
  kind: { id: "kind", label: "Kind", text: (a) => kindWord(a.kind_label), width: 104, order: "text" },
  owner: { id: "owner", label: "Owner", text: (a) => nameOf(a.owner_email), width: 130, order: "text" },
  status: { id: "status", label: "Status", text: (a) => statusWord(a.status?.value) || "None", cell: (a) => (a.status ? <Status word={statusWord(a.status.value)} /> : <Quiet />), width: 104, order: "text" },
  updated: { id: "updated", label: "Updated", text: (a) => day(a.updated_at), cell: (a) => <When at={a.updated_at} />, width: 104, order: "time" },
  access: { id: "access", label: "Who can open it", text: (a) => whoOpens(a, nameOf), width: 140 },
  tags: { id: "tags", label: "Tags", text: (a) => a.tags.join(", ") || "None", cell: (a) => <TagChips tags={a.tags} />, width: 150 },
  collections: { id: "collections", label: "Collections", text: (a) => named(a.collections) || "None", cell: (a) => orNone(named(a.collections)), width: 150, hidden: true },
  project: { id: "project", label: "Project", text: (a) => named(a.projects) || "None", cell: (a) => orNone(named(a.projects)), width: 150, hidden: true },
  size: { id: "size", label: "Size", text: (a) => formatBytes(a.size_bytes), width: 84, order: "amount", number: true, hidden: true },
  created: { id: "created", label: "Created", text: (a) => day(a.created_at), cell: (a) => <When at={a.created_at} />, width: 104, order: "time", hidden: true },
});

type Choices = (filter: string, name?: (value: string) => string | undefined) => FilterChoice[];

const helped = (choices: FilterChoice[], help: (value: string) => string | undefined): FilterChoice[] => choices.map((c) => ({ ...c, help: help(c.value) }));

/** A project that holds others is offered with them, and alone. */
const projectHelp = (value: string) => (value.startsWith("only:") ? "Without the projects inside it" : undefined);

const ACCESS: Record<string, string> = { owner: "Only the owner", people: "People", persona: "A persona", signed_in: "Everyone signed in", link: "Anyone with the link", shared_with_you: "Shared with you" };
const UNOPENED: Record<string, string> = { "30d": "Not opened for 30 days", "90d": "Not opened for 90 days", "180d": "Not opened for 180 days", never: "Never opened" };
const NOT_THERE: Record<string, string> = { left: "No longer here", key: "Not a person" };

/** Whose it is, for a reader who looks at everybody's. */
export function ownerColumn<T extends Pick<AssetRow, "owner_email" | "owner_state">>(nameOf: NameOf): ListColumn<T> {
  const note = (r: T) => NOT_THERE[r.owner_state ?? ""];
  return {
    id: "owner",
    label: "Owner",
    text: (r) => [nameOf(r.owner_email), note(r)].filter(Boolean).join(", "),
    cell: (r) => <span className="grid"><span className="truncate">{nameOf(r.owner_email)}</span>{note(r) && <span className="truncate text-xs text-muted-foreground">{note(r)}</span>}</span>,
    width: 170,
    order: "text",
  };
}

/** The same in the one line a phone has. */
export function OwnerWords({ row, nameOf }: { row: Pick<AssetRow, "owner_email" | "owner_state">; nameOf: NameOf }) {
  if (row.owner_state !== "left") return <>{nameOf(row.owner_email)}</>;
  return <span className="inline-flex items-center gap-1"><TriangleAlert aria-hidden className="size-3.5 text-warn" />{nameOf(row.owner_email)}, no longer here</span>;
}

const OWNER_STATE: Record<string, string> = { left: "The owner has left", key: "Made with a key", person: "A person" };

const only = (id: string, label: string, options: FilterChoice[]): ListFilter => ({ id, label, kind: "only", options });

/** The ways to narrow a list of assets. The first ones stand beside the search. */
export function assetFilters(choices: Choices, { known, admin = false }: { /** The list is read: a filter with nothing to choose is left out. */ known: boolean; admin?: boolean }): ListFilter[] {
  const several = (id: string, label: string, name?: (value: string) => string | undefined): ListFilter => ({ id, label, options: choices(id, name) });
  const projects = choices("project");
  const kinds = choices("kind").map((c) => ({ ...c, label: kindWord(c.label ?? c.value) }));
  const all: ListFilter[] = [
    { id: "kind", label: "Kind", options: helped(kinds, (v) => KIND_HELP[v]) },
    several("tag", "Tag"),
    several("owner", "Owner"),
    { id: "status", label: "Status", options: helped(choices("status", (v) => STATUS[v as AssetStatusValue]?.word), (v) => STATUS[v as AssetStatusValue]?.help) },
    ...(!known || projects.some((c) => c.value !== "none") ? [{ id: "project", label: "Project", options: helped(projects, projectHelp) }] : []),
    several("collection", "Collection"),
    only("verified", "Verified", choices("verified")),
    only("starred", "Starred", choices("starred")),
    only("incomplete", "Not complete", choices("incomplete")),
    several("access", "Who can open it", (v) => ACCESS[v]),
    { id: "updated", label: "Updated", kind: "days", options: choices("updated") },
    { id: "created", label: "Created", kind: "days", options: choices("created") },
    several("connection", "Made from"),
    several("source", "Table or operation"),
    several("unopened", "Not opened", (v) => UNOPENED[v]),
    ...(admin ? [several("owner_state", "Kind of owner", (v) => OWNER_STATE[v])] : []),
    // Older links and views name these two. They are shown so that they can be taken off.
    { ...several("every_tag", "With every tag"), elsewhere: true },
    { ...several("content_type", "File type"), elsewhere: true },
  ];
  return all.filter((f) => !known || f.elsewhere || f.kind === "days" || f.options.length > 0);
}
