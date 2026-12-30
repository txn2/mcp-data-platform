import { useState } from "react";
import { FolderKanban } from "lucide-react";

import { useProjects } from "@/api/portal/hooks/projects";
import { useOpenEpics } from "@/api/portal/hooks/work";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { compareNames } from "@/lib/sortByName";
import { mayDo } from "../projects/words";
import { NewItemSheet } from "../projects/work/NewItemSheet";

const SMALL = { open: true, kind: "small", title: "New work item", dirty: false } as const;

/** Adds a work item: first which project it is in, then the item. */
export function NewWork({ only, onClose }: { /** The project the list is narrowed to. */ only?: string; onClose: () => void }) {
  const read = useProjects("active");
  const writable = (read.data?.projects ?? []).filter((p) => mayDo(p.role).write);
  const [chosen, setChosen] = useState<string | null>(null);
  // With one to choose from, nothing is asked.
  const project = chosen ?? (writable.length === 1 ? writable[0]!.id : writable.find((p) => p.id === only)?.id) ?? "";
  if (project) return <InProject project={project} onClose={onClose} />;
  const items = [...writable].sort((a, b) => compareNames(a.name, b.name)).map((p) => ({ id: p.id, name: p.name, detail: p.parent, icon: FolderKanban }));
  return (
    <Sheet {...SMALL} onClose={onClose} footer={<Button type="button" variant="outline" onClick={onClose}>Cancel</Button>}>
      <PickOneField
        label="Project" help="Only projects where you can add work items." value={null} onChange={setChosen}
        source={{ word: ["project", "projects"], placeholder: "Search projects", items, loading: read.isPending, failed: read.isError, onRetry: () => void read.refetch() }}
      />
    </Sheet>
  );
}

function InProject({ project, onClose }: { project: string; onClose: () => void }) {
  const epics = useOpenEpics(project);
  if (epics.data) return <NewItemSheet project={project} epics={epics.data} onClose={onClose} />;
  return (
    <Sheet {...SMALL} onClose={onClose} footer={<Button type="button" variant="outline" onClick={onClose}>Cancel</Button>}>
      {epics.isError ? <NotLoaded small what="The epics of the project" onRetry={() => void epics.refetch()} /> : <Loading label="Loading epics" />}
    </Sheet>
  );
}
