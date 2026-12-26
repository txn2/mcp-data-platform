import { useState } from "react";
import { Plus, X } from "lucide-react";

import { toastWithUndo } from "@/api/changes";
import { relate, unrelate, useProjectChange, type Relation } from "@/api/portal/hooks/projectDetails";
import type { ProjectAbout } from "@/api/portal/hooks/projectItems";
import { Button, IconButton } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import type { PickItem } from "@/lib/picker";
import { ArchivedTag, LinkTo, PartCard, SheetButtons } from "../parts";
import { useProjectSource } from "../projectSource";
import { shorten, toProject, type PartProps } from "../words";

const PLAIN = "Is related to";
/** How two projects stand to each other, from either side. */
const WAYS = [
  { value: "related", label: PLAIN, back: PLAIN },
  { value: "needs", label: "Depends on", back: "Is required by" },
  { value: "needed", label: "Is required by", back: "Depends on" },
  { value: "after", label: "Follows", back: "Precedes" },
  { value: "before", label: "Precedes", back: "Follows" },
  { value: "own", label: "Custom", back: "" },
];
const WORDS_MAX = 100;

/** The projects this one is related to. A relation gives nobody access. */
export function RelatedCard({ project, may, about, onNavigate }: PartProps & { about: ProjectAbout }) {
  const [adding, setAdding] = useState(false);
  const [failed, setFailed] = useState<{ id: string; why: string } | null>(null);
  const out = useProjectChange((other: string) => unrelate(project.id, other));
  const related = about.related.map((r) => ({ ...r, id: r.id ?? "" }));
  const take = (r: (typeof related)[number]) => {
    setFailed(null);
    out.mutate(r.id, {
      onSuccess: () => toastWithUndo(`“${shorten(r.name)}” removed`, () => relate(project.id, { other: r.id, label: r.label ?? "", label_other: r.label_other }), () => void out.refresh(), `“${shorten(r.name)}” added again`),
      onError: (e) => setFailed({ id: r.id, why: e.message }),
    });
  };
  return (
    <PartCard title="Related projects" count={related.length || undefined} side={may.write && <Button type="button" variant="outline" aria-label="Add related project" onClick={() => setAdding(true)}><Plus aria-hidden />Add</Button>}>
      {related.length === 0
        ? <p className="text-muted-foreground">No related projects.</p>
        : <ul className="divide-y">{related.map((r) => (
            <li key={r.id} className="flex items-center gap-2 py-1.5">
              <div className="min-w-0 flex-1 wrap-anywhere">
                <div className="text-xs text-muted-foreground">{r.label || PLAIN}</div>
                <LinkTo to={toProject(r.id)} onNavigate={onNavigate} className="text-link">{r.name}</LinkTo>{r.status === "archived" && <ArchivedTag />}
                {failed && failed.id === r.id && <div role="alert"><Note tone="error" title="The relation could not be removed">{failed.why}</Note></div>}
              </div>
              {may.write && <IconButton label={`Remove ${shorten(r.name)}`} variant="ghost" disabled={out.isPending} onClick={() => take(r)}><X aria-hidden /></IconButton>}
            </li>
          ))}</ul>}
      {adding && <RelateSheet id={project.id} name={project.name} related={related.map((r) => r.id)} onClose={() => setAdding(false)} />}
    </PartCard>
  );
}

function RelateSheet({ id, name, related, onClose }: { id: string; name: string; related: string[]; onClose: () => void }) {
  const [other, setOther] = useState<PickItem | null>(null);
  const [how, setHow] = useState("related");
  const [here, setHere] = useState("");
  const [there, setThere] = useState("");
  const add = useProjectChange((r: Relation) => relate(id, r));
  const source = useProjectSource((p) => (p.id === id ? "This project" : related.includes(p.id) ? "Already related" : undefined));
  const way = WAYS.find((w) => w.value === how)!;
  const own = how === "own";
  const send = () => {
    if (!other) return;
    const said = own ? { label: here.trim(), label_other: there.trim() || PLAIN } : { label: way.label, label_other: way.back };
    add.mutate({ other: other.id, ...said }, {
      onSuccess: () => {
        onClose();
        toastWithUndo(`“${shorten(other.name)}” added`, () => unrelate(id, other.id), () => void add.refresh());
      },
    });
  };
  return (
    <Sheet
      open
      kind="small"
      title="Add related project"
      about="The relation is shown on both projects. It does not give anyone access."
      dirty={[other, here, there].some(Boolean)}
      busy={add.isPending}
      onClose={onClose}
      onSubmit={send}
      failure={add.error && <Note tone="error" title="The project could not be added">{add.error.message}</Note>}
      footer={<SheetButtons busy={add.isPending} doing="Adding…" onClose={onClose}>Add</SheetButtons>}
    >
      <PickOneField label="Project" required missing="Select a project." source={source} known={other ? [other] : []} value={other?.id ?? null} onChange={(_, item) => setOther(item)} />
      <div className="grid gap-1">
        <ListField label={`Relation of “${shorten(name)}” to this project`} required value={how} onChange={setHow} options={WAYS} />
        {!own && <p role="status" className="text-xs text-muted-foreground">On {other ? `“${shorten(other.name)}”` : "the other project"}, this is shown as: <b>{way.back}</b> “{shorten(name)}”.</p>}
      </div>
      {own && (
        <>
          <TextField label="Text on this project" required max={WORDS_MAX} example="Shares its budget with" value={here} onChange={setHere} />
          <TextField label="Text on the other project" max={WORDS_MAX} help={`Leave empty to show “${PLAIN}”.`} example="Gets budget from" value={there} onChange={setThere} />
        </>
      )}
    </Sheet>
  );
}
