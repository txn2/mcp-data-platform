import { Button } from "@/components/ui/button";
import { useState } from "react";
import { FolderKanban } from "lucide-react";
import { useItemProjects, useItemsProjects, type ProjectKind, type ProjectRef } from "@/api/portal/hooks/projects";
import { AddToProjectDialog } from "./AddToProjectDialog";
import { ProjectTags } from "./ProjectTags";

/** useProjectsOf is the projects an item is in: a secret's are also the ones whose work uses it (#3158), as its list says. */
function useProjectsOf(kind: ProjectKind, id: string): ProjectRef[] {
  const used = kind === "secret";
  const linked = useItemProjects(kind, used ? "" : id).data?.projects;
  const related = useItemsProjects(kind, used ? [id] : []).data?.[id];
  return (used ? related : linked) ?? [];
}

// ItemProjectsLine is an item's projects on its own page (#2990): each a
// link, and Add to project, which also takes it out of one. Only projects
// the reader is on are named.
export function ItemProjectsLine({ kind, id, name, onNavigate }: { kind: ProjectKind; id: string; name: string; onNavigate: (path: string) => void }) {
  const [adding, setAdding] = useState(false);
  const projects = useProjectsOf(kind, id);
  return (
    <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground" data-testid="item-projects">
      <FolderKanban className="size-3.5" aria-hidden />
      <span>{projects.length === 0 ? "In no project" : "Projects"}</span>
      <ProjectTags refs={projects.map((p) => ({ id: p.id, name: p.name }))} onNavigate={onNavigate} />
      <Button type="button" variant="link" size="xs" className="px-0" onClick={() => setAdding(true)}>
        Add to project
      </Button>
      {adding && <AddToProjectDialog kind={kind} items={[{ id, name }]} onClose={() => setAdding(false)} onNavigate={onNavigate} />}
    </div>
  );
}
