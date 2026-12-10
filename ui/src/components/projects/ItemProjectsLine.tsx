import { useState } from "react";
import { FolderKanban } from "lucide-react";
import { useItemProjects, type ProjectKind } from "@/api/portal/hooks/projects";
import { AddToProjectDialog } from "./AddToProjectDialog";
import { ProjectTags } from "./ProjectTags";

// ItemProjectsLine is an item's projects on its own page (#2990): each a
// link, and Add to project, which also takes it out of one. Only projects
// the reader is on are named.
export function ItemProjectsLine({ kind, id, name, onNavigate }: { kind: ProjectKind; id: string; name: string; onNavigate: (path: string) => void }) {
  const [adding, setAdding] = useState(false);
  const projects = useItemProjects(kind, id).data?.projects ?? [];
  return (
    <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground" data-testid="item-projects">
      <FolderKanban className="size-3.5" aria-hidden />
      <span>{projects.length === 0 ? "In no project" : "Projects"}</span>
      <ProjectTags refs={projects.map((p) => ({ id: p.id, name: p.name }))} onNavigate={onNavigate} />
      <button type="button" className="text-primary hover:underline" onClick={() => setAdding(true)}>
        Add to project
      </button>
      {adding && <AddToProjectDialog kind={kind} items={[{ id, name }]} onClose={() => setAdding(false)} />}
    </div>
  );
}
