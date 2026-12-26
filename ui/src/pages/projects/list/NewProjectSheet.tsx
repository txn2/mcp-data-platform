import { useState } from "react";
import { SheetButtons } from "../parts";

import { toastWithUndo } from "@/api/changes";
import { useAttributeGroups, type AttributeGroup } from "@/api/portal/hooks/attributes";
import { dropProject, useStartProject } from "@/api/portal/hooks/projectList";
import type { ProjectRow } from "@/api/portal/hooks/projectHeader";
import { AttributeField } from "@/components/attributes/AttributeFields";
import { refusedAttribute, sentEntries, type Draft } from "@/components/attributes/attributeDraft";
import { attributeRef } from "@/components/attributes/attributeFormat";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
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
  const [draft, setDraft] = useState<Draft>({});
  const { data } = useAttributeGroups("project");
  const groups = (data ?? []).filter((g) => g.on_every_project);
  const start = useStartProject();
  const refused = start.error?.message ?? "";
  const wrong = refusedIn(groups, refused);

  const send = () => {
    start.mutate(
      { name: name.trim(), description: purpose.trim(), parent: inside?.id ?? parent?.id, ...allFilled(groups, draft) },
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
      dirty={[name, purpose, parent, hasText(draft)].some(Boolean)}
      busy={start.isPending}
      onSubmit={send}
      failure={refused && !wrong && <Note tone="error" title="The project could not be created">{refused}</Note>}
      footer={<SheetButtons busy={start.isPending} doing="Creating…" onClose={onClose}>Create project</SheetButtons>}
    >
      <p>You will be the lead. Add other people on the Team page after the project is created.</p>
      <TextField label="Name" required max={NAME_MAX} example={EXAMPLE} value={name} onChange={setName} />
      <TextAreaField label="Description" help="One or two sentences. Shown in search results and at the top of the project." max={PURPOSE_MAX} value={purpose} onChange={setPurpose} />
      {!inside && <PartOf value={parent} onChange={setParent} />}
      {groups.map((g) => <GroupFields key={g.key} group={g} draft={draft} wrong={wrong} refused={refused} onChange={(ref, entries) => setDraft((d) => ({ ...d, [ref]: entries }))} />)}
    </Sheet>
  );
}

function PartOf({ value, onChange }: { value: PickItem | null; onChange: (parent: PickItem | null) => void }) {
  const source = useProjectSource(reasonOf);
  return <PickOneField label="Parent project" help="The team of the parent project can also open this project." empty="None" source={source} known={value ? [value] : []} value={value?.id ?? null} onChange={(_, item) => onChange(item)} />;
}

const hasText = (draft: Draft) => Object.values(draft).some((d) => d.some((e) => e.text));

/** The attribute that the server's sentence is about. */
function refusedIn(groups: AttributeGroup[], refused: string): string | undefined {
  return groups.flatMap((g) => {
    const key = refusedAttribute(refused, { attributes: g.attributes.map((a) => ({ ...a, values: [] })) });
    return key ? [attributeRef(g.key, key)] : [];
  })[0];
}

function GroupFields({ group: g, draft, wrong, refused, onChange }: { group: AttributeGroup; draft: Draft; wrong?: string; refused: string; onChange: (ref: string, entries: Draft[string]) => void }) {
  return (
    <section className="grid gap-5 border-t pt-4">
      <h3 className="font-semibold">{g.label}</h3>
      {g.attributes.filter((a) => !a.retired).map((a) => {
        const ref = attributeRef(g.key, a.key);
        const options = a.options?.filter((o) => !o.retired);
        return <AttributeField key={ref} attribute={{ ...a, options }} entries={draft[ref] ?? []} error={wrong === ref ? refused : undefined} onChange={(entries) => onChange(ref, entries)} />;
      })}
    </section>
  );
}

function allFilled(groups: AttributeGroup[], draft: Draft) {
  const attributes = Object.fromEntries(groups.map((g) => [g.key, filled(g, draft)] as const).filter(([, values]) => Object.keys(values).length > 0));
  return Object.keys(attributes).length > 0 ? { attributes } : {};
}

/** The values that were filled in, as the server reads them. */
function filled(group: AttributeGroup, draft: Draft): Record<string, unknown> {
  const set = group.attributes.map((a) => [a.key, sentEntries(a, draft[attributeRef(group.key, a.key)] ?? [])] as const);
  return Object.fromEntries(set.filter(([, v]) => v !== null));
}
