import { useMemo, useState } from "react";
import { atLeast, useProjects, useProjectWork, type ProjectView, type ProjectWorkItem, type SubProject } from "@/api/portal/hooks/projects";
import { ListedAttributes, ListedValue, useListedColumns, useListedValues, valueOf } from "@/components/attributes/ListedAttributes";
import { compareValues, sortable } from "@/components/attributes/attributeFormat";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { compareNames } from "@/lib/sortByName";
import { inApp } from "@/lib/inApp";
import { matchesItem } from "./ItemSection";
import { SortHead, type SortState } from "./SectionTable";
import { NewProjectDialog } from "./NewProjectDialog";
import { KIND_LABEL, formatDate } from "./projectFormat";

interface Col {
  label: string;
  /** Puts two rows in this column's order, null for a column with no order. */
  compare: ((a: SubProject, b: SubProject, asc: boolean) => number) | null;
  render: (p: SubProject) => React.ReactNode;
}

const byText = (of: (p: SubProject) => string): Col["compare"] => (a, b, asc) => (asc ? 1 : -1) * compareNames(of(a), of(b));
const byNumber = (of: (p: SubProject) => number): Col["compare"] => (a, b, asc) => (asc ? 1 : -1) * (of(a) - of(b));

// SubProjectsTable is a parent project's sub-projects at the top of its
// Overview (#2987): status, Leads, the attributes shown in lists (#3156),
// what each holds and when it last changed, sortable. A
// sub-project the reader cannot open is not listed or counted by the server.
export function SubProjectsTable(props: { view: ProjectView; onNavigate: (path: string) => void }) {
  const subs = props.view.sub_projects ?? [];
  if (subs.length === 0) return <NoSubProjects {...props} />;
  return (
    <ListedAttributes kind="project" ids={subs.map((s) => s.id)} onNavigate={props.onNavigate}>
      <SubProjectRows {...props} subs={subs} />
    </ListedAttributes>
  );
}

function SubProjectRows({ view, subs, onNavigate }: { view: ProjectView; subs: SubProject[]; onNavigate: (path: string) => void }) {
  const [archived, setArchived] = useState(false);
  const [creating, setCreating] = useState(false);
  const [sort, setSort] = useState<SortState>({ col: -1, asc: true });
  const projects = useProjects("active").data?.projects ?? [];
  const listed = useListedColumns();
  const values = useListedValues();
  const archivedCount = subs.filter((s) => s.status === "archived").length;
  const columns: Col[] = [
    { label: "Status", compare: byText((p) => p.status), render: (p) => <Badge variant={p.status === "archived" ? "secondary" : "default"}>{p.status === "archived" ? "Archived" : "Active"}</Badge> },
    { label: "Lead", compare: byText((p) => p.leads.join(", ")), render: (p) => p.leads.join(", ") || "—" },
    ...listed.map(
      (c): Col => ({
        label: c.label,
        compare: sortable(c) ? (a, b, asc) => compareValues(valueOf(values[a.id], c.ref), valueOf(values[b.id], c.ref), asc) : null,
        render: (p) => <ListedValue id={p.id} column={c} />,
      }),
    ),
    { label: "Items", compare: byNumber((p) => p.item_count), render: (p) => p.item_count },
    { label: "People", compare: byNumber((p) => p.team_size), render: (p) => p.team_size },
    { label: "Last change", compare: byText((p) => p.updated_at), render: (p) => formatDate(p.updated_at) },
  ];
  const compare = (sort.col < 0 ? null : columns[sort.col]?.compare) ?? byText((p) => p.name)!;
  const rows = subs.filter((s) => archived || s.status !== "archived").sort((a, b) => compare(a, b, sort.asc) || compareNames(a.name, b.name));
  return (
    <section aria-labelledby="sub-projects" className="overflow-hidden rounded-xl border bg-card">
      <div className="flex flex-wrap items-center gap-2 border-b px-4 py-2">
        <h2 id="sub-projects" className="text-[15px] font-semibold">
          Sub-projects <span className="text-xs font-normal text-muted-foreground">{subs.length - archivedCount}</span>
        </h2>
        {archivedCount > 0 && (
          <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <input type="checkbox" checked={archived} onChange={(e) => setArchived(e.target.checked)} />
            Show archived ({archivedCount})
          </label>
        )}
        {atLeast(view, "member") && (
          <Button size="sm" variant="outline" className="ml-auto" onClick={() => setCreating(true)}>
            New sub-project
          </Button>
        )}
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            <SortHead label="Name" col={-1} sort={sort} onSort={setSort} />
            {columns.map((c, i) => (c.compare ? <SortHead key={`${i}:${c.label}`} label={c.label} col={i} sort={sort} onSort={setSort} /> : <TableHead key={`${i}:${c.label}`}>{c.label}</TableHead>))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((p) => (
            <TableRow key={p.id}>
              <TableCell className="whitespace-normal">
                <button type="button" className="font-medium hover:underline" onClick={() => onNavigate(`/projects/${encodeURIComponent(p.id)}`)}>
                  {p.name}
                </button>
                {p.description && <div className="line-clamp-1 text-xs text-muted-foreground">{p.description}</div>}
              </TableCell>
              {columns.map((c, i) => (
                <TableCell key={`${i}:${c.label}`}>{c.render(p)}</TableCell>
              ))}
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {creating && (
        <NewProjectDialog projects={projects} parent={view.id} onClose={() => setCreating(false)} onCreated={(id) => onNavigate(`/projects/${encodeURIComponent(id)}`)} />
      )}
    </section>
  );
}

/** NoSubProjects is a one-line section keeping New sub-project in reach, where sub-projects go (#2996). */
function NoSubProjects({ view, onNavigate }: { view: ProjectView; onNavigate: (path: string) => void }) {
  const [creating, setCreating] = useState(false);
  const projects = useProjects("active").data?.projects ?? [];
  if (!atLeast(view, "member")) return null;
  return (
    <section aria-labelledby="sub-projects" className="flex flex-wrap items-center gap-2 rounded-xl border bg-card px-4 py-2">
      <h2 id="sub-projects" className="text-[15px] font-semibold">
        Sub-projects
      </h2>
      <Button size="sm" variant="outline" className="ml-auto" onClick={() => setCreating(true)}>
        New sub-project
      </Button>
      {creating && (
        <NewProjectDialog projects={projects} parent={view.id} onClose={() => setCreating(false)} onCreated={(id) => onNavigate(`/projects/${encodeURIComponent(id)}`)} />
      )}
    </section>
  );
}

// WorkWithin is a project's linked work with every sub-project's (#2987),
// one table labelled by project, narrowed by kind and by the Overview's search.
export function WorkWithin({ view, query, onNavigate }: { view: ProjectView; query: string; onNavigate: (path: string) => void }) {
  const { data, isLoading } = useProjectWork(view.id, true);
  const [kind, setKind] = useState<string>("all");
  const all: ProjectWorkItem[] = useMemo(() => Object.values(data?.items ?? {}).flatMap((v) => v ?? []), [data]);
  const kinds = useMemo(() => [...new Set(all.map((it) => it.kind))], [all]);
  const rows = all
    .filter((it) => (kind === "all" || it.kind === kind) && matchesItem(it, query))
    .sort((a, b) => compareNames(a.name, b.name));
  if (isLoading) return <p className="text-sm text-muted-foreground">Loading…</p>;
  return (
    <section aria-labelledby="work-within" className="overflow-hidden rounded-xl border bg-card">
      <div className="flex flex-wrap items-center gap-1.5 border-b px-4 py-2">
        <h2 id="work-within" className="mr-2 text-[15px] font-semibold">
          Work
        </h2>
        {["all", ...kinds].map((k) => (
          <button
            key={k}
            type="button"
            aria-pressed={kind === k}
            onClick={() => setKind(k)}
            className={`rounded-full border px-2.5 py-0.5 text-xs ${kind === k ? "border-primary bg-primary/10 text-primary" : "text-muted-foreground"}`}
          >
            {k === "all" ? "All" : KIND_LABEL[k as keyof typeof KIND_LABEL]} {k === "all" ? all.length : all.filter((it) => it.kind === k).length}
          </button>
        ))}
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Name</TableHead>
            <TableHead>Kind</TableHead>
            <TableHead>Project</TableHead>
            <TableHead>Owner</TableHead>
            <TableHead>Updated</TableHead>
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
              </TableCell>
              <TableCell>{KIND_LABEL[it.kind]}</TableCell>
              <TableCell>
                <button type="button" className="hover:underline" onClick={() => onNavigate(`/projects/${encodeURIComponent(it.project)}`)}>
                  {it.project_name}
                </button>
              </TableCell>
              <TableCell>{String(it.facts.owner ?? "") || "—"}</TableCell>
              <TableCell>{formatDate(it.facts.updated_at) || "—"}</TableCell>
            </TableRow>
          ))}
          {rows.length === 0 && (
            <TableRow>
              <TableCell colSpan={5} className="py-6 text-center text-sm text-muted-foreground">
                Nothing here that you can open.
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
    </section>
  );
}
