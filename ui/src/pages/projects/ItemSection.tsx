import { useMemo, useState, type ReactNode } from "react";
import type { ProjectItem, ProjectKind } from "@/api/portal/hooks/projects";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { compareNames } from "@/lib/sortByName";
import { KIND_LABEL, formatDate } from "./projectFormat";

// ItemSection is one kind of linked work on a project's Overview (#2892):
// that kind's own columns, each sortable, and the rows the reader can open.
// The server lists only what the reader may open, so nothing here filters
// for access.

interface Column {
  label: string;
  /** The value a column sorts by. */
  sort: (it: ProjectItem) => string;
  render: (it: ProjectItem) => ReactNode;
}

const fact = (it: ProjectItem, k: string): string => {
  const v = it.facts?.[k];
  return v === undefined || v === null ? "" : String(v);
};

const text = (label: string, k: string): Column => ({ label, sort: (it) => fact(it, k), render: (it) => fact(it, k) || "—" });
const date = (label: string, k: string): Column => ({ label, sort: (it) => fact(it, k), render: (it) => formatDate(fact(it, k)) || "—" });

/** COLUMNS are the columns each kind is listed with, after its name. */
export const COLUMNS: Record<ProjectKind, Column[]> = {
  site: [text("Environments", "environments"), text("Owner", "owner"), date("Updated", "updated_at")],
  application: [text("Current release", "release"), text("Owner", "owner")],
  automation: [text("Owner", "owner")],
  asset: [{ label: "Type", sort: (it) => kindOrType(it), render: (it) => kindOrType(it) }, text("Owner", "owner"), date("Updated", "updated_at")],
  collection: [{ label: "Type", sort: (it) => kindOrType(it), render: (it) => kindOrType(it) }, text("Owner", "owner"), date("Updated", "updated_at")],
  knowledge_page: [text("Updated by", "updated_by"), date("Updated", "updated_at")],
  resource: [text("Type", "type"), { label: "Library", sort: (it) => library(it), render: (it) => library(it) }, text("Owner", "owner"), date("Updated", "updated_at")],
  resource_folder: [{ label: "Library", sort: (it) => library(it), render: (it) => library(it) }],
  connection: [text("Type", "kind")],
  prompt: [text("Owner", "owner")],
};

function kindOrType(it: ProjectItem): string {
  return it.kind === "collection" ? "Collection" : fact(it, "type") || KIND_LABEL[it.kind];
}

function library(it: ProjectItem): string {
  const scope = fact(it, "scope");
  if (scope === "global") return "Global";
  if (scope === "persona") return `Persona ${fact(it, "scope_id")}`;
  if (scope === "project") return "A project's Resources";
  return fact(it, "scope_id") || scope;
}

/** inApp is an item's portal address as the shell navigates to it. */
export function inApp(path: string | undefined): string {
  if (!path) return "";
  return path.startsWith("/portal/") ? path.slice("/portal".length) : path;
}

/** sortItems orders items by one column, then by name. */
export function sortItems(items: ProjectItem[], by: (it: ProjectItem) => string, asc: boolean): ProjectItem[] {
  const dir = asc ? 1 : -1;
  return [...items].sort((a, b) => dir * (compareNames(by(a), by(b)) || compareNames(a.name, b.name)));
}

/** matchesItem reports whether q appears in an item's name or any fact. */
export function matchesItem(it: ProjectItem, q: string): boolean {
  const needle = q.trim().toLowerCase();
  if (!needle) return true;
  return [it.name, ...Object.values(it.facts ?? {}).map(String)].some((v) => v.toLowerCase().includes(needle));
}

export function ItemSection({
  title,
  kinds,
  items,
  canUnlink,
  onNavigate,
  onUnlink,
  onLink,
  list,
}: {
  title: string;
  kinds: ProjectKind[];
  items: ProjectItem[];
  canUnlink: boolean;
  onNavigate: (path: string) => void;
  onUnlink: (it: ProjectItem) => void;
  onLink?: () => void;
  /** The portal's list of this kind, filtered to the project (#2990). */
  list?: { label: string; path: string };
}) {
  const columns = COLUMNS[kinds[0]!];
  const [sort, setSort] = useState<{ col: number; asc: boolean }>({ col: -1, asc: true });
  const rows = useMemo(() => {
    const by = sort.col < 0 ? (it: ProjectItem) => it.name.toLowerCase() : columns[sort.col]!.sort;
    return sortItems(items, by, sort.asc);
  }, [items, sort, columns]);
  const head = (label: string, col: number) => (
    <TableHead key={label} aria-sort={sort.col === col ? (sort.asc ? "ascending" : "descending") : "none"}>
      <button type="button" className="font-medium hover:underline" onClick={() => setSort({ col, asc: sort.col === col ? !sort.asc : true })}>
        {label}
        {sort.col === col ? (sort.asc ? " ↑" : " ↓") : ""}
      </button>
    </TableHead>
  );
  const id = `section-${kinds[0]}`;
  return (
    <section aria-labelledby={id} className="overflow-hidden rounded-xl border bg-card">
      <div className="flex items-center justify-between border-b px-4 py-2">
        <h2 id={id} className="text-[15px] font-semibold">
          {title} <span className="text-xs font-normal text-muted-foreground">{items.length}</span>
        </h2>
        <span className="flex items-center gap-1">
          {list && (
            <Button variant="ghost" size="sm" onClick={() => onNavigate(list.path)}>
              See in {list.label}
            </Button>
          )}
          {onLink && (
            <Button variant="ghost" size="sm" onClick={onLink}>
              Link
            </Button>
          )}
        </span>
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            {head("Name", -1)}
            {columns.map((c, i) => head(c.label, i))}
            {canUnlink && (
              <TableHead>
                <span className="sr-only">Actions</span>
              </TableHead>
            )}
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((it) => (
            <TableRow key={`${it.kind}:${it.id}`}>
              <TableCell className="whitespace-normal">
                {it.path ? (
                  <button type="button" className="font-medium hover:underline" onClick={() => onNavigate(inApp(it.path))}>
                    {it.name}
                  </button>
                ) : (
                  <span className="font-medium">{it.name}</span>
                )}
                {fact(it, "description") && <div className="line-clamp-1 text-xs text-muted-foreground">{fact(it, "description")}</div>}
              </TableCell>
              {columns.map((c) => (
                <TableCell key={c.label}>{c.render(it)}</TableCell>
              ))}
              {canUnlink && (
                <TableCell className="text-right">
                  <Button variant="ghost" size="sm" aria-label={`Remove ${it.name} from the project`} onClick={() => onUnlink(it)}>
                    Remove
                  </Button>
                </TableCell>
              )}
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </section>
  );
}
