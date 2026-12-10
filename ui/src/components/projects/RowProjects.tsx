import { createContext, useContext, useState } from "react";
import type { ProjectKind, ProjectRef } from "@/api/portal/hooks/projects";
import { AddToProjectDialog } from "./AddToProjectDialog";
import { ProjectTags } from "./ProjectTags";

// RowProjects is a list row's projects (#2990): its tags, and Add to project
// in place for a row in none. Clicks stay inside it, so the row does not open.
// Nothing shows until the row's projects are known. inline sits at the end of
// a line the row already has, for a list whose rows keep to two lines.
export function RowProjects({
  kind,
  id,
  name,
  refs,
  onNavigate,
  inline,
}: {
  kind: ProjectKind;
  id: string;
  name: string;
  refs: ProjectRef[] | undefined;
  onNavigate: (path: string) => void;
  inline?: boolean;
}) {
  const [adding, setAdding] = useState(false);
  if (!refs) return null;
  return (
    <span className={inline ? "flex min-w-0 shrink-0 items-center gap-1 overflow-hidden" : "mt-1 flex flex-wrap items-center gap-1"} onClick={(e) => e.stopPropagation()}>
      <ProjectTags refs={refs} onNavigate={onNavigate} />
      {refs.length === 0 && (
        <button type="button" className="text-[11px] text-primary hover:underline" onClick={() => setAdding(true)}>
          Add to project
        </button>
      )}
      {adding && <AddToProjectDialog kind={kind} items={[{ id, name }]} onClose={() => setAdding(false)} />}
    </span>
  );
}

/** What a list's rows read their projects from, when the list provides them. */
export interface RowProjectsSource {
  kind: ProjectKind;
  tags: Record<string, ProjectRef[]>;
  onNavigate: (path: string) => void;
}

export const RowProjectsContext = createContext<RowProjectsSource | null>(null);

/** ListedProjects is a row's projects from the list it is in; nothing outside a list that provides them. */
export function ListedProjects({ id, name, inline }: { id: string; name: string; inline?: boolean }) {
  const src = useContext(RowProjectsContext);
  if (!src) return null;
  return <RowProjects kind={src.kind} id={id} name={name} refs={src.tags[id]} onNavigate={src.onNavigate} inline={inline} />;
}
