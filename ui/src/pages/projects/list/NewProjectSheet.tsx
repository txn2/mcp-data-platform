import { useState } from "react";
import { SheetButtons } from "../parts";

import { toastWithUndo } from "@/api/changes";
import { useAttributeGroups } from "@/api/portal/hooks/attributes";
import { dropProject, useStartProject } from "@/api/portal/hooks/projectList";
import type { ProjectRow } from "@/api/portal/hooks/projectHeader";
import { useNewAttributes } from "@/components/attributes/NewAttributes";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import type { PickItem } from "@/lib/picker";
import { useProjectSource } from "../projectSource";
import { NAME_MAX, PURPOSE_MAX, takesSubProject, TOO_DEEP, toProject, type Navigate } from "../words";

const reasonOf = (p: ProjectRow) => {
  if (!takesSubProject(p)) return TOO_DEEP;
  return p.role === "viewer" ? "You have view-only access" : undefined;
};

const EXAMPLE = "Store openings";

/** Starts a project, or one inside another (#3315). */
export function NewProjectSheet({ inside, onClose, onNavigate, onChanged }: {
  /** Set where it is started from the project it belongs in. */
  inside?: { id: string; name: string };
  onClose: () => void;
  onNavigate: Navigate;
  onChanged: () => void;
}) {
  const [name, setName] = useState("");
  const [purpose, setPurpose] = useState("");
  const [parent, setParent] = useState<PickItem | null>(null);
  const { data } = useAttributeGroups("project");
  const groups = (data ?? []).filter((g) => g.on_every_project);
  const start = useStartProject();
  const own = useNewAttributes(groups, start.error);

  const send = () => {
    start.mutate(
      { name: name.trim(), description: purpose.trim(), parent: inside?.id ?? parent?.id, ...own.sent() },
      {
        onSuccess: (made) => {
          onClose();
          onNavigate(toProject(made.id));
          toastWithUndo(`“${name.trim().slice(0, 60)}” created`, () => dropProject(made.id).then(() => onNavigate("/projects")), onChanged, "Project removed");
        },
      },
    );
  };

  return (
    <Sheet
      open
      onClose={onClose}
      title="New project"
      about={inside ? `In ${inside.name}` : undefined}
      dirty={[name, purpose, parent, own.touched].some(Boolean)}
      busy={start.isPending}
      onSubmit={send}
      failure={own.failure("The project could not be created")}
      footer={<SheetButtons busy={start.isPending} doing="Creating…" onClose={onClose}>Create project</SheetButtons>}
    >
      <p>You will be the lead. Add other people on the Team page after the project is created.</p>
      <TextField label="Name" required max={NAME_MAX} example={EXAMPLE} value={name} onChange={setName} />
      <TextAreaField label="Description" help="One or two sentences. Shown in search results and at the top of the project." max={PURPOSE_MAX} value={purpose} onChange={setPurpose} />
      {!inside && <PartOf value={parent} onChange={setParent} />}
      {own.fields}
    </Sheet>
  );
}

function PartOf({ value, onChange }: { value: PickItem | null; onChange: (parent: PickItem | null) => void }) {
  const source = useProjectSource(reasonOf);
  return <PickOneField label="Parent project" help="The team of the parent project can also open this project." empty="None" source={source} known={value ? [value] : []} value={value?.id ?? null} onChange={(_, item) => onChange(item)} />;
}
