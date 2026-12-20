import { useMemo, useState } from "react";
import { useAttributeMatches, type AttributeReason } from "@/api/portal/hooks/attributes";
import { useProjects, type ProjectSummary } from "@/api/portal/hooks/projects";
import { AttributeChips, FilterRefused, NothingMatches } from "@/components/attributes/AttributeChips";
import { AttributeFilter } from "@/components/attributes/AttributeFilter";
import { AttributeCells, AttributeLine, ListedAttributes, useListedColumns, valueOf } from "@/components/attributes/ListedAttributes";
import { compareValues, sortable } from "@/components/attributes/attributeFormat";
import { parseTerm, useAttributeParam } from "@/components/attributes/attributeTerms";
import { SectionCard } from "@/components/patterns/SectionCard";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useIsMobile } from "@/hooks/useIsMobile";
import { compareNames, compareOrdinal } from "@/lib/sortByName";
import { NewProjectDialog } from "./NewProjectDialog";
import { SortHead } from "./SectionTable";
import { ROLE_LABEL, formatDate } from "./projectFormat";

// ProjectsPage lists the projects the caller is on the team of (#2892):
// named on it, on a parent of it, or through a persona. Sub-projects sit
// under their parent until the list is searched, filtered or sorted. The
// attributes shown in lists are columns, and the Attributes filter finds
// projects by what they hold (#3156). Anyone signed in may start a project.

type Show = "active" | "archived";

/** matches reports whether a project's name or description holds q, ignoring case. */
export function matches(p: ProjectSummary, q: string): boolean {
  const needle = q.trim().toLowerCase();
  return !needle || [p.name, p.description].some((f) => (f ?? "").toLowerCase().includes(needle));
}

/** ordered lists each top-level project followed by its sub-projects, depth first. */
export function ordered(all: ProjectSummary[]): { project: ProjectSummary; depth: number }[] {
  const ids = new Set(all.map((p) => p.id));
  const out: { project: ProjectSummary; depth: number }[] = [];
  const walk = (parent: string | undefined, depth: number) => {
    for (const p of all.filter((x) => (parent ? x.parent_id === parent : !x.parent_id || !ids.has(x.parent_id)))) {
      out.push({ project: p, depth });
      if (depth < 3) walk(p.id, depth + 1);
    }
  };
  walk(undefined, 0);
  return out;
}

/** heldDirectly is the projects that hold a value for every filter themselves: a sub-project has its parent's work, not its value. */
export function heldDirectly(matches: Record<string, AttributeReason[]>, terms: string[]): Set<string> {
  const asked = terms.map((t) => parseTerm(t).attribute);
  return new Set(Object.keys(matches).filter((id) => asked.every((a) => matches[id]!.some((r) => r.attribute === a && !r.project))));
}

/** The order of the list: by a column, or as a tree when none is chosen. */
interface Order {
  by: string;
  asc: boolean;
}

interface Row {
  project: ProjectSummary;
  depth: number;
}

/** inOrder sorts projects by a column: an attribute by its value, one that holds none last. */
export function inOrder(projects: ProjectSummary[], { by, asc }: Order): ProjectSummary[] {
  const dir = asc ? 1 : -1;
  const compare = (a: ProjectSummary, b: ProjectSummary) => {
    if (by === "name") return dir * compareNames(a.name, b.name);
    if (by === "role") return dir * compareNames(a.role, b.role);
    if (by === "updated") return dir * compareOrdinal(a.updated_at, b.updated_at);
    return compareValues(valueOf(a.attributes, by), valueOf(b.attributes, by), asc);
  };
  return [...projects].sort((a, b) => compare(a, b) || compareNames(a.name, b.name));
}

export function ProjectsPage({ onNavigate }: { onNavigate: (path: string) => void }) {
  const [show, setShow] = useState<Show>("active");
  const { data, isLoading, error } = useProjects(show);
  const [query, setQuery] = useState("");
  const [creating, setCreating] = useState(false);
  const [terms, setTerms] = useAttributeParam();
  const found = useAttributeMatches("project", terms);
  const [order, setOrder] = useState<Order | null>(null);
  const all = useMemo(() => data?.projects ?? [], [data]);
  const rows = useMemo<Row[]>(() => {
    const held = terms.length > 0 ? heldDirectly(found.data ?? {}, terms) : undefined;
    const left = all.filter((p) => matches(p, query) && (!held || held.has(p.id)));
    if (!order && !held && !query.trim()) return ordered(left);
    return (order ? inOrder(left, order) : left).map((project) => ({ project, depth: 0 }));
  }, [all, query, terms, found.data, order]);
  const values = useMemo(() => Object.fromEntries(rows.map((r) => [r.project.id, r.project.attributes ?? []])), [rows]);
  const open = (id: string) => onNavigate(`/projects/${encodeURIComponent(id)}`);

  const actions = (
    <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto">
      <Input type="search" aria-label="Search projects" placeholder="Search by name or description" className="h-9 w-full sm:w-72" value={query} onChange={(e) => setQuery(e.target.value)} />
      <SegmentedControl
        label="Show"
        value={show}
        onChange={setShow}
        options={[
          { value: "active", label: "Active projects", text: "Active" },
          { value: "archived", label: "Archived projects", text: "Archived" },
        ]}
      />
      <AttributeFilter kind="project" terms={terms} onChange={setTerms} />
      <Button size="sm" onClick={() => setCreating(true)}>
        New project
      </Button>
    </div>
  );

  const body = () => {
    if (error) {
      return (
        <Alert variant="destructive">
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
      );
    }
    if (found.error) return <FilterRefused error={found.error} nouns="projects" />;
    if (isLoading || found.isLoading) return <p className="text-sm text-muted-foreground">Loading…</p>;
    if (rows.length === 0 && terms.length > 0) return <NothingMatches noun="project" onClear={() => setTerms([])} />;
    if (rows.length === 0) return <Empty searching={!!query.trim()} archived={show === "archived"} onNew={() => setCreating(true)} />;
    return (
      <ListedAttributes kind="project" ids={[]} held={values} terms={terms} onNavigate={onNavigate}>
        <ProjectRows rows={rows} order={order} onOrder={setOrder} onOpen={open} />
      </ListedAttributes>
    );
  };

  return (
    <div className="space-y-4">
      <SectionCard title="Projects" action={actions}>
        <div className="space-y-3">
          <AttributeChips kind="project" terms={terms} matches={found.data} onChange={setTerms} />
          {body()}
        </div>
      </SectionCard>
      {creating && (
        <NewProjectDialog
          projects={all}
          onClose={() => setCreating(false)}
          onCreated={(id) => {
            setCreating(false);
            open(id);
          }}
        />
      )}
    </div>
  );
}

interface RowsProps {
  rows: Row[];
  order: Order | null;
  onOrder: (o: Order) => void;
  onOpen: (id: string) => void;
}

function ProjectRows(props: RowsProps) {
  return useIsMobile() ? <ProjectCards {...props} /> : <ProjectsTable {...props} />;
}

function ProjectsTable({ rows, order, onOrder, onOpen }: RowsProps) {
  const columns = useListedColumns();
  const head = (by: string, label: string) => (
    <SortHead key={by} label={label} col={0} sort={{ col: order?.by === by ? 0 : -1, asc: order?.asc ?? true }} onSort={({ asc }) => onOrder({ by, asc })} />
  );
  return (
    <Table>
      <TableHeader>
        <TableRow>
          {head("name", "Name")}
          {columns.map((c) => (sortable(c) ? head(c.ref, c.label) : <TableHead key={c.ref}>{c.label}</TableHead>))}
          {head("role", "Your role")}
          {head("updated", "Updated")}
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map(({ project: p, depth }) => (
          <TableRow key={p.id} className="cursor-pointer" onClick={() => onOpen(p.id)}>
            <TableCell className="whitespace-normal">
              <div style={{ paddingLeft: depth * 20 }}>
                <ProjectName project={p} onOpen={onOpen} />
              </div>
            </TableCell>
            <AttributeCells id={p.id} />
            <TableCell>{roleOf(p)}</TableCell>
            <TableCell>{formatDate(p.updated_at)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** ProjectCards is the same projects on a phone. */
function ProjectCards({ rows, onOpen }: RowsProps) {
  return (
    <ul className="space-y-2.5">
      {rows.map(({ project: p }) => (
        <li key={p.id} className="rounded-xl border bg-card p-3.5 text-sm">
          <ProjectName project={p} onOpen={onOpen} />
          <AttributeLine id={p.id} className="text-sm" />
          <dl className="mt-0.5 grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-x-3 gap-y-0.5">
            <dt className="text-muted-foreground">Your role</dt>
            <dd>{roleOf(p)}</dd>
            <dt className="text-muted-foreground">Updated</dt>
            <dd>{formatDate(p.updated_at)}</dd>
          </dl>
        </li>
      ))}
    </ul>
  );
}

const roleOf = (p: ProjectSummary) => (p.role ? ROLE_LABEL[p.role] : "Administrator");

function ProjectName({ project: p, onOpen }: { project: ProjectSummary; onOpen: (id: string) => void }) {
  return (
    <>
      <button
        type="button"
        className="text-left font-medium hover:underline"
        onClick={(e) => {
          e.stopPropagation();
          onOpen(p.id);
        }}
      >
        {p.name}
      </button>
      {p.status === "archived" && (
        <Badge variant="secondary" className="ml-2">
          Archived
        </Badge>
      )}
      {p.description && <div className="line-clamp-2 text-xs text-muted-foreground">{p.description}</div>}
    </>
  );
}

function Empty({ searching, archived, onNew }: { searching: boolean; archived: boolean; onNew: () => void }) {
  if (searching) return <p className="text-sm text-muted-foreground">No project matches the search.</p>;
  if (archived) return <p className="text-sm text-muted-foreground">No archived projects.</p>;
  return (
    <div className="flex flex-col items-center gap-3 rounded-lg border border-dashed p-10 text-center" data-testid="projects-empty">
      <p className="text-base font-medium">You are on no project yet</p>
      <p className="max-w-md text-sm text-muted-foreground">
        A project gathers a team and everything made for a piece of work: its brief and knowledge pages, its Resources, and the sites, applications, automations and assets it uses.
      </p>
      <Button size="sm" onClick={onNew}>
        New project
      </Button>
    </div>
  );
}
