import { useMemo, useState } from "react";
import { ChevronDown } from "lucide-react";
import { useProjectCounts, useProjects, type ProjectKind, type ProjectSummary } from "@/api/portal/hooks/projects";
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { compareNames } from "@/lib/sortByName";
import { cn } from "@/lib/utils";
import type { ProjectParam } from "./projectParam";

/** projectTree is the projects in tree order, each with its depth; a project whose parent is not listed is a root. */
export function projectTree(projects: Pick<ProjectSummary, "id" | "name" | "parent_id">[]): { id: string; name: string; depth: number }[] {
  const ids = new Set(projects.map((p) => p.id));
  const children = new Map<string, typeof projects>();
  for (const p of projects) {
    const parent = p.parent_id && ids.has(p.parent_id) ? p.parent_id : "";
    children.set(parent, [...(children.get(parent) ?? []), p]);
  }
  const out: { id: string; name: string; depth: number }[] = [];
  const walk = (parent: string, depth: number) => {
    for (const p of [...(children.get(parent) ?? [])].sort((a, b) => compareNames(a.name, b.name))) {
      out.push({ id: p.id, name: p.name, depth });
      if (depth < 4) walk(p.id, depth + 1);
    }
  };
  walk("", 0);
  return out;
}

/** filterLabel is what the filter's button says is chosen. */
function filterLabel(project: string, projects: Pick<ProjectSummary, "id" | "name">[]): string {
  if (!project) return "Any";
  if (project === "none") return "In no project";
  return projects.find((p) => p.id === project)?.name ?? "A project";
}

// ProjectFilter is the Project filter every list page carries (#2990): a
// searchable picker over the projects the person is on, nested by parent,
// each with how many of the page's items the person can open in it, with In
// no project, and Include sub-projects on by default.
export function ProjectFilter({ kind, value, onChange }: { kind?: ProjectKind; value: ProjectParam; onChange: (p: ProjectParam) => void }) {
  const [q, setQ] = useState("");
  const [open, setOpen] = useState(false);
  const counts = useProjectCounts(open ? kind : undefined, value.sub).data;
  const data = useProjects("active").data;
  const projects = useMemo(() => data?.projects ?? [], [data]);
  const tree = useMemo(() => projectTree(projects), [projects]);
  const shown = q.trim() ? tree.filter((p) => p.name.toLowerCase().includes(q.trim().toLowerCase())) : tree;
  const current = filterLabel(value.project, projects);
  if (projects.length === 0 && !value.project) return null;
  const pick = (project: string) => onChange({ project, sub: value.sub });
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        <button type="button" aria-label={`Project: ${current}`} className={cn("inline-flex h-9 items-center gap-1 rounded-md border bg-background px-3 text-sm", value.project && "border-primary text-primary")}>
          Project: {current}
          <ChevronDown className="size-4" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-72 p-2">
        <Input type="search" aria-label="Find a project" placeholder="Find a project" value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => e.stopPropagation()} className="mb-2 h-8" />
        <div role="listbox" aria-label="Projects" className="max-h-64 overflow-auto">
          <Choice label="Any" selected={!value.project} onPick={() => pick("")} />
          {shown.map((p) => (
            <Choice key={p.id} label={p.name} depth={p.depth} count={counts?.[p.id]} selected={value.project === p.id} onPick={() => pick(p.id)} />
          ))}
          <Choice label="In no project" selected={value.project === "none"} onPick={() => pick("none")} />
        </div>
        <label className="mt-2 flex items-center gap-2 border-t pt-2 text-sm">
          <input type="checkbox" checked={value.sub} onChange={(e) => onChange({ project: value.project, sub: e.target.checked })} />
          Include sub-projects
        </label>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function Choice({ label, depth = 0, count, selected, onPick }: { label: string; depth?: number; count?: number; selected: boolean; onPick: () => void }) {
  return (
    <button
      type="button"
      role="option"
      aria-selected={selected}
      onClick={onPick}
      style={{ paddingLeft: `${0.5 + depth * 1}rem` }}
      className={cn("flex w-full items-center gap-2 rounded px-2 py-1 text-left text-sm hover:bg-accent", selected && "bg-accent font-medium")}
    >
      <span className="min-w-0 flex-1 truncate">{label}</span>
      {count !== undefined && <span className="shrink-0 text-xs tabular-nums text-muted-foreground">{count}</span>}
    </button>
  );
}
