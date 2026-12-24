import { createContext, useContext, useState } from "react";
import type { ProjectKind, ProjectRef } from "@/api/portal/hooks/projects";
import { AddToProjectDialog } from "./AddToProjectDialog";
import { ProjectTags } from "./ProjectTags";

// RowProjects is a list row's projects (#2990): its tags, and, where the list
// offers it (the In no project section of a list grouped by project), Add to
// project in place for a row in none. A click on a tag, on Add to project or in its
// dialog stays inside, so the row does not open; a click beside them opens
// the row as a click anywhere else on it does.
// Nothing shows until the row's projects are known. inline sits at the end of
// a line the row already has, for a list whose rows keep to two lines.
export function RowProjects({
  kind,
  id,
  name,
  refs,
  onNavigate,
  inline,
  offerAdd,
}: {
  kind: ProjectKind;
  id: string;
  name: string;
  refs: ProjectRef[] | undefined;
  onNavigate: (path: string) => void;
  inline?: boolean;
  offerAdd?: boolean;
}) {
  const [adding, setAdding] = useState(false);
  if (!refs) return null;
  return (
    <span className={inline ? "flex min-w-0 shrink-0 items-center gap-1 overflow-hidden" : "mt-1 flex flex-wrap items-center gap-1"}>
      <ProjectTags refs={refs} onNavigate={onNavigate} />
      {offerAdd && refs.length === 0 && (
        <button
          type="button"
          className="text-xs text-primary hover:underline"
          onClick={(e) => {
            e.stopPropagation();
            setAdding(true);
          }}
        >
          Add to project
        </button>
      )}
      {adding && (
        // A dialog's clicks reach the row through React's tree, portal or not.
        <span onClick={(e) => e.stopPropagation()}>
          <AddToProjectDialog kind={kind} items={[{ id, name }]} onClose={() => setAdding(false)} onNavigate={onNavigate} />
        </span>
      )}
    </span>
  );
}

/** What a list's rows read their projects from, when the list provides them. */
export interface RowProjectsSource {
  kind: ProjectKind;
  tags: Record<string, ProjectRef[]>;
  onNavigate: (path: string) => void;
  /** Rows offer Add to project in place: the In no project section of a grouped list. */
  offerAdd?: boolean;
}

export const RowProjectsContext = createContext<RowProjectsSource | null>(null);

/** ListedProjects is a row's projects from the list it is in; nothing outside a list that provides them. */
export function ListedProjects({ id, name, inline }: { id: string; name: string; inline?: boolean }) {
  const src = useContext(RowProjectsContext);
  if (!src) return null;
  return <RowProjects kind={src.kind} id={id} name={name} refs={src.tags[id]} onNavigate={src.onNavigate} inline={inline} offerAdd={src.offerAdd} />;
}
