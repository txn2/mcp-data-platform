import type { ListColumn } from "@/components/ui/list";
import type { FilterChoice, ListFilter } from "@/components/ui/list-filters";
import { When } from "@/components/ui/values";
import { TagChips, type NameOf } from "@/pages/assets/list/columns";
import { KIND_WORD } from "@/pages/assets/parts/words";
import { changedAt, day, kindOfFile, sizeOf, type Item } from "./items";

const Quiet = ({ children = "None" }: { children?: string }) => <span className="text-muted-foreground">{children}</span>;
const fileOf = (item: Item) => (item.kind === "file" ? item.row : null);

/** When and by whom a file was changed or shared. For what holds files: when the newest one came. */
function whenOf(item: Item, shared: boolean): { at?: string | null; by?: string } {
  if (item.kind !== "file") return { at: changedAt(item) };
  const share = shared ? item.row.shared : undefined;
  return share ? { at: share.at, by: share.by } : { at: item.row.updated_at, by: item.row.changed_by || item.row.uploader_email };
}

/** "2 days ago, You" */
export function WhenAndWho({ item, nameOf, shared }: { item: Item; nameOf: NameOf; shared: boolean }) {
  const { at, by } = whenOf(item, shared);
  if (!at) return <Quiet>{item.kind === "file" ? "Not known" : "Nothing yet"}</Quiet>;
  return <>{item.kind === "person" || item.kind === "library" ? "Newest " : ""}<When at={at} />{by ? `, ${nameOf(by)}` : ""}</>;
}

const listed = (names: string[] = []) => names.join(", ") || "None";
const FILES_ONLY = { hidden: true } as const;

/** What the lists of files say of each. */
export function fileColumns({ nameOf, shared, admin }: { nameOf: NameOf; /** The list is of what others shared. */ shared: boolean; admin: boolean }): ListColumn<Item>[] {
  const words = (item: Item) => {
    const { at, by } = whenOf(item, shared);
    return [day(at), by && nameOf(by)].filter(Boolean).join(", ");
  };
  return [
    { id: shared ? "shared" : "changed", label: shared ? "Shared" : "Changed", text: words, cell: (i) => <WhenAndWho item={i} nameOf={nameOf} shared={shared} />, width: 190, order: "time" },
    { id: "size", label: "Size", text: sizeOf, width: 84, order: "amount", number: true },
    { id: "kind", label: "Kind", text: (i) => (i.kind === "file" ? kindOfFile(i.row) : ""), width: 110, ...FILES_ONLY },
    { id: "person", label: "Uploaded by", text: (i) => nameOf(fileOf(i)?.uploader_email ?? ""), width: 140, ...FILES_ONLY },
    { id: "tags", label: "Tags", text: (i) => listed(fileOf(i)?.tags), cell: (i) => <TagChips tags={fileOf(i)?.tags ?? []} />, width: 150, ...FILES_ONLY },
    { id: "project", label: "Project", text: (i) => listed(fileOf(i)?.projects.map((p) => p.name)), width: 150, ...FILES_ONLY },
    ...(admin ? [{ id: "read", label: "Last opened", text: (i: Item) => day(fileOf(i)?.last_read_at) || "Not yet", width: 110, ...FILES_ONLY }] : []),
  ];
}

export const libraryColumns: ListColumn<Item>[] = [
  { id: "changed", label: "Newest", text: (i) => day(changedAt(i)), cell: (i) => <WhenAndWho item={i} nameOf={String} shared={false} />, width: 150 },
  { id: "size", label: "Size", text: sizeOf, width: 84, number: true },
];

export const peopleColumns: ListColumn<Item>[] = [
  { id: "newest", label: "Changed", text: (i) => day(changedAt(i)), cell: (i) => <WhenAndWho item={i} nameOf={String} shared={false} />, width: 150, order: "time" },
  { id: "files", label: "Size", text: sizeOf, width: 84, order: "amount", number: true },
];

type Choices = (filter: string, name?: (value: string) => string | undefined) => FilterChoice[];

const GROUPS: Record<string, string> = { pictures: "Pictures", documents: "Documents", tables: "Tables", media: "Video and sound", other: "Other" };
const MAY: Record<string, string> = { read: "You can only read it", change: "You can change it" };

/** The ways to narrow a list of files. */
export function fileFilters(choices: Choices, { known, shared, admin, project }: { known: boolean; shared: boolean; admin: boolean; /** The files are those of one project. */ project: boolean }): ListFilter[] {
  const several = (id: string, label: string, name?: (value: string) => string | undefined): ListFilter => ({ id, label, options: choices(id, name) });
  const only = (id: string, label: string): ListFilter => ({ id, label, kind: "only", options: choices(id) });
  const all: ListFilter[] = [
    several("group", "Kind", (v) => GROUPS[v]),
    several("tag", "Tag"),
    ...(shared ? [several("shared_by", "Shared by"), several("may", "What you can do", (v) => MAY[v])] : [several("person", "Uploaded by")]),
    { id: "changed", label: "Changed", kind: "days", options: choices("changed") },
    ...(project ? [] : [{ ...several("project", "Project"), options: choices("project").map((c) => ({ ...c, help: c.value.startsWith("only:") ? "Without the projects inside it" : undefined })) }]),
    only("new", "New"),
    ...(admin ? [only("unopened", "Not opened for 30 days")] : []),
    // Older links name the kind alone.
    { ...several("kind", "File type", (v) => KIND_WORD[v]), elsewhere: true },
  ];
  return all.filter((f) => !known || f.elsewhere || f.kind === "days" || f.options.some((o) => o.value !== "none"));
}

export const peopleFilters = (choices: Choices): ListFilter[] => [
  { id: "persona", label: "Persona", options: choices("persona") },
  { id: "new", label: "With new files", kind: "only", options: choices("new") },
];
