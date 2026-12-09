import { useMemo, useState } from "react";
import { useProjects, type ProjectSummary } from "@/api/portal/hooks/projects";
import { SectionCard } from "@/components/patterns/SectionCard";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { NewProjectDialog } from "./NewProjectDialog";
import { ROLE_LABEL, formatDate } from "./projectFormat";

// ProjectsPage lists the projects the caller is on the team of (#2892):
// named on it, on a parent of it, or through a persona. Sub-projects sit
// under their parent. Anyone signed in may start a project.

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

export function ProjectsPage({ onNavigate }: { onNavigate: (path: string) => void }) {
  const [show, setShow] = useState<Show>("active");
  const { data, isLoading, error } = useProjects(show);
  const [query, setQuery] = useState("");
  const [creating, setCreating] = useState(false);
  const all = useMemo(() => data?.projects ?? [], [data]);
  const rows = useMemo(() => (query.trim() ? all.filter((p) => matches(p, query)).map((project) => ({ project, depth: 0 })) : ordered(all)), [all, query]);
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
      <Button size="sm" onClick={() => setCreating(true)}>
        New project
      </Button>
    </div>
  );

  return (
    <div className="space-y-4">
      <SectionCard title="Projects" action={actions}>
        {error ? (
          <Alert variant="destructive">
            <AlertDescription>{error.message}</AlertDescription>
          </Alert>
        ) : isLoading ? (
          <p className="text-sm text-muted-foreground">Loading…</p>
        ) : rows.length === 0 ? (
          <Empty searching={!!query.trim()} archived={show === "archived"} onNew={() => setCreating(true)} />
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Name</TableHead>
                <TableHead>Your role</TableHead>
                <TableHead>Updated</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map(({ project: p, depth }) => (
                <TableRow key={p.id} className="cursor-pointer" onClick={() => open(p.id)}>
                  <TableCell className="whitespace-normal">
                    <div style={{ paddingLeft: depth * 20 }}>
                      <button type="button" className="font-medium hover:underline" onClick={() => open(p.id)}>
                        {p.name}
                      </button>
                      {p.status === "archived" && (
                        <Badge variant="secondary" className="ml-2">
                          Archived
                        </Badge>
                      )}
                      {p.description && <div className="line-clamp-2 text-xs text-muted-foreground">{p.description}</div>}
                    </div>
                  </TableCell>
                  <TableCell>{p.role ? ROLE_LABEL[p.role] : "Administrator"}</TableCell>
                  <TableCell>{formatDate(p.updated_at)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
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
