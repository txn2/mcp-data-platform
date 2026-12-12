import { useMemo, useState, type ReactNode } from "react";
import { ChevronDown, ChevronRight, type LucideIcon } from "lucide-react";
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
  resource: [text("Type", "type"), { label: "Lives in", sort: (it) => library(it), render: (it) => library(it) }, text("Owner", "owner"), date("Updated", "updated_at")],
  resource_folder: [{ label: "Lives in", sort: (it) => library(it), render: (it) => library(it) }],
  connection: [text("Type", "kind")],
  webhook_source: [
    { label: "Input", sort: (it) => fact(it, "input"), render: (it) => INPUT_LABEL[fact(it, "input")] ?? fact(it, "input") },
    { label: "Status", sort: (it) => fact(it, "status"), render: (it) => STATUS_LABEL[fact(it, "status")] ?? fact(it, "status") },
    text("Events, 24 h", "events_last_day"),
    date("Last event", "last_event_at"),
    { label: "Read by", sort: (it) => readers(it), render: (it) => readers(it) || "Nothing reads it" },
  ],
  dataset: [text("Connection", "connection"), text("Description", "description"), { label: "Owners", sort: (it) => owners(it), render: (it) => owners(it) || "—" }],
  prompt: [text("Owner", "owner")],
};

/** The words a webhook source's input and health are shown in. */
const INPUT_LABEL: Record<string, string> = { http: "HTTP", imap: "Mail", database: "Database" };
const STATUS_LABEL: Record<string, string> = { healthy: "Healthy", waiting: "Waiting for its first event", failing: "Failing", disabled: "Turned off" };

const listFact = (it: ProjectItem, k: string): string => (Array.isArray(it.facts?.[k]) ? (it.facts[k] as unknown[]).map(String).join(", ") : "");
const readers = (it: ProjectItem) => listFact(it, "automations");
const owners = (it: ProjectItem) => listFact(it, "owners");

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

/** SectionHeader is a section's title and count, with its kind's icon, the collapse control and its actions. */
function SectionHeader({
  id,
  kind,
  title,
  count,
  icon: Icon,
  collapsed,
  onToggle,
  list,
  onNavigate,
  onLink,
  linkLabel,
}: {
  id: string;
  kind: ProjectKind;
  title: string;
  count: number;
  icon?: LucideIcon;
  collapsed: boolean;
  onToggle?: () => void;
  list?: { label: string; path: string };
  onNavigate: (path: string) => void;
  onLink?: () => void;
  linkLabel: string;
}) {
  return (
    <div className={`flex items-center gap-2 py-2 pr-4 ${onToggle ? "pl-2" : "pl-4"} ${collapsed ? "" : "border-b"}`}>
      {onToggle && <SectionToggle title={title} body={`${id}-body`} collapsed={collapsed} onToggle={onToggle} />}
      {Icon && <Icon className="size-[18px] shrink-0" aria-hidden data-testid={`section-icon-${kind}`} />}
      <h2 id={id} className="text-[15px] font-semibold">
        {title} <span className="text-xs font-normal text-muted-foreground">{count}</span>
      </h2>
      <span className="ml-auto flex items-center gap-1">
        {list && (
          <Button variant="ghost" size="sm" onClick={() => onNavigate(list.path)}>
            See in {list.label}
          </Button>
        )}
        {onLink && (
          <Button variant="ghost" size="sm" onClick={onLink}>
            {linkLabel}
          </Button>
        )}
      </span>
    </div>
  );
}

/** SectionToggle opens and collapses a section (#3000). */
function SectionToggle({ title, body, collapsed, onToggle }: { title: string; body: string; collapsed: boolean; onToggle: () => void }) {
  const Chevron = collapsed ? ChevronRight : ChevronDown;
  return (
    <Button variant="ghost" size="sm" className="h-8 px-1.5" aria-expanded={!collapsed} aria-controls={body} aria-label={`${collapsed ? "Open" : "Collapse"} ${title}`} onClick={onToggle}>
      <Chevron className="size-4" aria-hidden />
    </Button>
  );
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
  detail,
  hidden = 0,
  linkLabel = "Link",
  icon,
  collapsed = false,
  onToggle,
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
  /** A line under an item's name, such as a site's access for the team (#2910). */
  detail?: (it: ProjectItem) => ReactNode;
  /** Linked items of these kinds the reader cannot open: counted, never named (#2996). */
  hidden?: number;
  /** The words on the section's add button. */
  linkLabel?: string;
  /** The left navigation's icon for the section's kind (#3000). */
  icon?: LucideIcon;
  /** Shown as its header alone; onToggle offers the control that opens and collapses it (#3000). */
  collapsed?: boolean;
  onToggle?: () => void;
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
      <SectionHeader id={id} kind={kinds[0]!} title={title} count={items.length} icon={icon} collapsed={collapsed} onToggle={onToggle} list={list} onNavigate={onNavigate} onLink={onLink} linkLabel={linkLabel} />
      {!collapsed && (
        <div id={`${id}-body`}>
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
                    {detail?.(it)}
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
          {hidden > 0 && <p className="border-t px-4 py-2 text-xs text-muted-foreground">{hidden} more you cannot open</p>}
        </div>
      )}
    </section>
  );
}
