import { useState } from "react";

import { bulkAutomations, useBulk } from "@/api/automations/list";
import { sayBulk, toastWithUndo } from "@/api/changes";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem } from "@/lib/picker";
import { useProjectSource } from "@/pages/projects/projectSource";
import { quoted, whyNot } from "../words";

const NOUNS = ["automation", "automations"] as const;

/** Puts one automation, or several, in a project. */
export function ProjectSheet({ ids, about, onClose, onAdded }: { ids: string[]; about: string; onClose: () => void; onAdded: () => void }) {
  const [project, setProject] = useState<PickItem | null>(null);
  const source = useProjectSource((p) => (p.role === "viewer" ? "You only read this one" : undefined));
  const work = useBulk();
  const send = () => {
    if (!project) return;
    const args = { project: project.id };
    work.mutate(() => bulkAutomations("add_to_project", ids, args), {
      onSuccess: (done) => {
        onClose();
        const text = done.skipped.length === 0 && ids.length === 1 ? `Added to ${quoted(project.name)}` : sayBulk(done, NOUNS, `added to ${quoted(project.name)}`);
        toastWithUndo(text, done.applied.length ? () => bulkAutomations("remove_from_project", done.applied, args) : undefined, onAdded);
      },
    });
  };
  return (
    <Sheet
      open
      kind="small"
      title="Add to a project"
      about={about}
      dirty={project !== null}
      busy={work.isPending}
      onClose={onClose}
      onSubmit={send}
      failure={work.isError && <Note tone="error" title="Nothing was added">{whyNot(work.error)}</Note>}
      footer={<><Button type="button" variant="outline" disabled={work.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={work.isPending && "Adding…"}>Add</Button></>}
    >
      <PickOneField label="Project" required missing="Choose a project." source={source} known={project ? [project] : []} value={project?.id ?? null} onChange={(_, item) => setProject(item)} />
    </Sheet>
  );
}
