import { useMemo, useState } from "react";
import { Cable, LoaderCircle } from "lucide-react";
import type { ProjectDependency, ProjectUses, ProjectView } from "@/api/portal/hooks/projects";
import { Table, TableBody, TableCell, TableHeader, TableRow } from "@/components/ui/table";
import { compareNames } from "@/lib/sortByName";
import { kindLabel } from "@/pages/settings/connections/constants";
import { inApp } from "./ItemSection";
import { KIND_LABEL } from "./projectFormat";
import { SectionHeader, SortHead, type SortState } from "./SectionTable";

// What a project's work reads and the project does not link (#2996), as a
// table like the sections of linked work above it (#3047). The server names
// only what the reader may open and counts the rest.

/** The section's title, which is also the name it is remembered collapsed under. */
export const USES_TITLE = "Used by this project's work";

const HIDDEN_WORK = "work you cannot open";

/** typeOf is what a thing is, and for a connection its kind too, so two connections of one name are told apart. */
export function typeOf(d: ProjectDependency): string {
  const type = KIND_LABEL[d.kind] ?? d.kind;
  const kind = d.kind === "connection" ? d.facts?.kind : undefined;
  return typeof kind === "string" && kind ? `${type} · ${kindLabel(kind)}` : type;
}

const nameOf = (d: ProjectDependency) => d.name || d.id;
const usersOf = (d: ProjectDependency) => d.used_by.map((u) => u.name || HIDDEN_WORK).join(", ");

/** matchingUses narrows the list to what has q in its name, its type or the name of the work using it. */
export function matchingUses(uses: ProjectUses | undefined, query: string): ProjectDependency[] {
  const q = query.trim().toLowerCase();
  return (uses?.unlinked ?? []).filter((d) => [nameOf(d), typeOf(d), usersOf(d)].some((v) => v.toLowerCase().includes(q)));
}

/** The columns, by the number a sort names them with; the name is -1, as in every section. */
const COLUMNS = [
  { label: "Type", sort: typeOf },
  { label: "Used by", sort: usersOf },
];

function sorted(deps: ProjectDependency[], { col, asc }: SortState): ProjectDependency[] {
  const by = COLUMNS[col]?.sort ?? nameOf;
  const dir = asc ? 1 : -1;
  return [...deps].sort((a, b) => dir * (compareNames(by(a), by(b)) || compareNames(nameOf(a), nameOf(b))));
}

const ID = "used-by-work";

/** UsedByWork is the section: one row for each thing used, sorted by type and then name until a heading is chosen. */
export function UsedByWork({
  view,
  uses,
  loading,
  query,
  collapsed,
  onToggle,
  onNavigate,
}: {
  view: ProjectView;
  uses: ProjectUses | undefined;
  loading: boolean;
  query: string;
  collapsed: boolean;
  onToggle: () => void;
  onNavigate: (path: string) => void;
}) {
  const [sort, setSort] = useState<SortState>({ col: 0, asc: true });
  const rows = useMemo(() => sorted(matchingUses(uses, query), sort), [uses, query, sort]);
  if (loading) return <WorkingOut />;
  // What the reader cannot open has no name to search by.
  const hidden = query.trim() ? 0 : (uses?.hidden ?? 0);
  if (rows.length + hidden === 0) return null;
  return (
    <section aria-labelledby={ID} className="overflow-hidden rounded-xl border bg-card">
      <SectionHeader id={ID} kind="uses" title={USES_TITLE} count={rows.length + hidden} icon={Cable} collapsed={collapsed} onToggle={onToggle} onNavigate={onNavigate} />
      {!collapsed && (
        <div id={`${ID}-body`}>
          <p className="border-b px-4 py-2 text-xs text-muted-foreground">Read by the work above and not linked to this project.</p>
          {rows.length > 0 && (
            <Table>
              <TableHeader>
                <TableRow>
                  <SortHead label="Name" col={-1} sort={sort} onSort={setSort} />
                  {COLUMNS.map((c, i) => (
                    <SortHead key={c.label} label={c.label} col={i} sort={sort} onSort={setSort} />
                  ))}
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((d) => (
                  <TableRow key={`${d.kind}:${d.id}`}>
                    <TableCell className="whitespace-normal break-words">
                      <Name name={nameOf(d)} path={d.path} className="font-medium" onNavigate={onNavigate} />
                    </TableCell>
                    <TableCell>{typeOf(d)}</TableCell>
                    <TableCell className="min-w-[12rem] whitespace-normal break-words">
                      <Users view={view} d={d} onNavigate={onNavigate} />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
          {hidden > 0 && <p className="border-t px-4 py-2 text-xs text-muted-foreground">{hidden} more you cannot open</p>}
        </div>
      )}
    </section>
  );
}

/** Users is the work using a thing, each name opening that work; work the reader cannot open is said to be, with no name. */
function Users({ view, d, onNavigate }: { view: ProjectView; d: ProjectDependency; onNavigate: (path: string) => void }) {
  return (
    <>
      {d.used_by.map((u, i) => (
        <span key={`${u.kind}:${u.id}`}>
          {i > 0 && ", "}
          {u.name ? (
            <Name name={u.name} path={view.items[u.kind]?.find((it) => it.id === u.id)?.path} onNavigate={onNavigate} />
          ) : (
            <span className="text-muted-foreground">{HIDDEN_WORK}</span>
          )}
        </span>
      ))}
    </>
  );
}

/** Name is an item's name, opening it where it has a page. */
function Name({ name, path, className = "", onNavigate }: { name: string; path?: string; className?: string; onNavigate: (path: string) => void }) {
  if (!path) return <span className={className}>{name}</span>;
  return (
    <button type="button" className={`text-left hover:underline ${className}`} onClick={() => onNavigate(inApp(path))}>
      {name}
    </button>
  );
}

/** WorkingOut holds the section's place until what the work uses arrives (#3000). */
function WorkingOut() {
  return (
    <section aria-labelledby={ID} aria-busy="true" className="space-y-1.5 rounded-xl border bg-card px-4 py-3">
      <h2 id={ID} className="text-[15px] font-semibold">
        {USES_TITLE}
      </h2>
      <p className="flex items-center gap-2 text-[13px] text-muted-foreground">
        <LoaderCircle className="size-3.5 animate-spin" aria-hidden />
        Working out what this project&apos;s work uses…
      </p>
    </section>
  );
}
