import { useMemo, useState } from "react";
import { atLeast, useProjects, useProjectWork, type ProjectView, type ProjectWorkItem, type SubProject } from "@/api/portal/hooks/projects";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { compareNames } from "@/lib/sortByName";
import { inApp, matchesItem } from "./ItemSection";
import { NewProjectDialog } from "./NewProjectDialog";
import { KIND_LABEL, formatDate } from "./projectFormat";

interface Col {
  label: string;
  sort: (p: SubProject) => string | number;
  render: (p: SubProject) => React.ReactNode;
}

/** listFields is the fields marked to show in project lists, in the order the first sub-project carries them. */
function listFields(subs: SubProject[]): { id: string; label: string }[] {
  const seen = new Map<string, string>();
  for (const s of subs) for (const f of s.fields) if (!seen.has(f.id)) seen.set(f.id, f.label);
  return [...seen].map(([id, label]) => ({ id, label }));
}

// SubProjectsTable is a parent project's sub-projects at the top of its
// Overview (#2987): status, Leads, the fields an administrator marks to show
// in project lists, what each holds and when it last changed, sortable. A
// sub-project the reader cannot open is not listed or counted by the server.
export function SubProjectsTable({ view, onNavigate }: { view: ProjectView; onNavigate: (path: string) => void }) {
  const subs = view.sub_projects ?? [];
  const [archived, setArchived] = useState(false);
  const [creating, setCreating] = useState(false);
  const [sort, setSort] = useState<{ col: number; asc: boolean }>({ col: -1, asc: true });
  const projects = useProjects("active").data?.projects ?? [];
  const fields = listFields(subs);
  const archivedCount = subs.filter((s) => s.status === "archived").length;
  const columns: Col[] = [
    { label: "Status", sort: (p) => p.status, render: (p) => <Badge variant={p.status === "archived" ? "secondary" : "default"}>{p.status === "archived" ? "Archived" : "Active"}</Badge> },
    { label: "Lead", sort: (p) => p.leads.join(", "), render: (p) => p.leads.join(", ") || "—" },
    ...fields.map((f) => ({
      label: f.label,
      sort: (p: SubProject) => p.fields.find((x) => x.id === f.id)?.value ?? "",
      render: (p: SubProject) => p.fields.find((x) => x.id === f.id)?.value || "—",
    })),
    { label: "Items", sort: (p) => p.item_count, render: (p) => p.item_count },
    { label: "People", sort: (p) => p.team_size, render: (p) => p.team_size },
    { label: "Last change", sort: (p) => p.updated_at, render: (p) => formatDate(p.updated_at) },
  ];
  const by = sort.col < 0 ? (p: SubProject) => p.name : columns[sort.col]!.sort;
  const dir = sort.asc ? 1 : -1;
  const rows = subs
    .filter((s) => archived || s.status !== "archived")
    .sort((a, b) => {
      const x = by(a);
      const y = by(b);
      const c = typeof x === "number" && typeof y === "number" ? x - y : compareNames(String(x), String(y));
      return dir * (c || compareNames(a.name, b.name));
    });
  if (subs.length === 0) return <NoSubProjects view={view} onNavigate={onNavigate} />;
  const head = (label: string, col: number) => (
    <TableHead key={label} aria-sort={sort.col === col ? (sort.asc ? "ascending" : "descending") : "none"}>
      <button type="button" className="font-medium hover:underline" onClick={() => setSort({ col, asc: sort.col === col ? !sort.asc : true })}>
        {label}
        {sort.col === col ? (sort.asc ? " ↑" : " ↓") : ""}
      </button>
    </TableHead>
  );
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
            {head("Name", -1)}
            {columns.map((c, i) => head(c.label, i))}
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
              {columns.map((c) => (
                <TableCell key={c.label}>{c.render(p)}</TableCell>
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
