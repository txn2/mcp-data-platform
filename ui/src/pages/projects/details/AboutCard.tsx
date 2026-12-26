import { useState } from "react";
import { Pencil } from "lucide-react";

import { changedSince, toastWithUndo } from "@/api/changes";
import { changeProject, setWorkKey, useKeyUsedBy, useProjectChange, type ProjectChange } from "@/api/portal/hooks/projectDetails";
import type { ProjectAbout } from "@/api/portal/hooks/projectItems";
import { useName } from "@/api/portal/hooks/names";
import { FactLine } from "@/components/attributes/FactLine";
import { Button, IconButton } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { PartCard, SheetButtons } from "../parts";
import { NAME_MAX, PURPOSE_MAX, type May, type PartProps } from "../words";

const LONG = 240;

/** What the project is called, what it is for, and the key of its work items. */
export function AboutCard({ project, may, about }: PartProps & { about: ProjectAbout }) {
  const [asked, setAsked] = useState<"about" | "key" | null>(null);
  const close = () => setAsked(null);
  return (
    <PartCard title="About this project" side={may.write && <Button type="button" variant="outline" aria-label="Edit the name and purpose" onClick={() => setAsked("about")}><Pencil aria-hidden />Edit</Button>}>
      <dl className="@container divide-y border-t">
        <FactLine name="Name"><span className="wrap-anywhere">{project.name}</span></FactLine>
        <FactLine name="Purpose">
          {project.description.trim()
            ? <Purpose text={project.description.trim()} />
            : <span className="text-muted-foreground">Nothing written yet.{may.write && " One or two sentences help people and assistants find the right project."}</span>}
        </FactLine>
        <FactLine name="Key" side={may.lead && <IconButton label="Change the key" variant="ghost" onClick={() => setAsked("key")}><Pencil aria-hidden /></IconButton>}>
          <b className="font-semibold">{project.key}</b> <span className="text-muted-foreground">in front of the number of each work item, as in <span className="whitespace-nowrap">{project.key}-42</span></span>
        </FactLine>
      </dl>
      {asked === "about" && <AboutSheet id={project.id} name={project.name} purpose={project.description} version={about.version} may={may} onClose={close} />}
      {asked === "key" && <KeySheet id={project.id} now={project.key} onClose={close} />}
    </PartCard>
  );
}

function Purpose({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  const long = text.length > LONG;
  return (
    <>
      <span className={cn("whitespace-pre-line wrap-anywhere", long && !all && "line-clamp-3")}>{text}</span>
      {long && <Button type="button" variant="link" className="-ml-1 px-1 md:h-6" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button>}
    </>
  );
}

function AboutSheet({ id, name: wasName, purpose: wasPurpose, version, may, onClose }: { id: string; name: string; purpose: string; version?: string; may: May; onClose: () => void }) {
  // What is under the reader's own text, so that what somebody else saved is told apart from it.
  const [base, setBase] = useState({ name: wasName, purpose: wasPurpose });
  const [name, setName] = useState(wasName);
  const [purpose, setPurpose] = useState(wasPurpose);
  const save = useProjectChange((c: ProjectChange) => changeProject(id, c, version));
  const since = changedSince(save.error);
  const by = useSavedBy(save.error);
  const change = changeOf(base, { name: name.trim(), purpose: purpose.trim() });
  const dirty = Object.keys(change).length > 0;
  const theirs = (now: string, was: string, mine: string) => (since && now !== was && mine !== was ? `${by} changed this while you were typing. Save again to put your text in its place.` : undefined);
  const send = () => {
    if (!dirty) {
      toast({ text: "Nothing was changed" });
      return onClose();
    }
    if (since) setBase({ name: wasName, purpose: wasPurpose });
    save.mutate(change, {
      onSuccess: () => {
        onClose();
        toastWithUndo("Saved", () => changeProject(id, { ...(change.name !== undefined && { name: wasName }), ...(change.description !== undefined && { description: wasPurpose }) }), () => void save.refresh());
      },
      onError: (e) => changedSince(e) && void save.refresh(),
    });
  };
  return (
    <Sheet
      open
      title="Name and purpose"
      dirty={dirty}
      busy={save.isPending}
      onClose={onClose}
      onSubmit={send}
      failure={save.error && <NotSaved error={save.error} by={by} />}
      footer={<SheetButtons busy={save.isPending} onClose={onClose}>Save</SheetButtons>}
    >
      <TextField label="Name" required max={NAME_MAX} value={name} onChange={setName} reason={may.lead ? undefined : "Only a Lead changes the name."} error={theirs(wasName, base.name, name)} />
      <TextAreaField label="Purpose" max={PURPOSE_MAX} help="One or two sentences. Shown on the Overview. People and assistants use them to find the project." value={purpose} onChange={setPurpose} error={theirs(wasPurpose, base.purpose, purpose)} />
    </Sheet>
  );
}

/** Who saved since this sheet was opened. */
function useSavedBy(error: Error | null): string {
  const email = changedSince(error)?.by;
  return useName(email) || email || "Someone else";
}

const changeOf = (base: { name: string; purpose: string }, now: { name: string; purpose: string }): ProjectChange => ({
  ...(now.name !== base.name && { name: now.name }),
  ...(now.purpose !== base.purpose && { description: now.purpose }),
});

const NotSaved = ({ error, by }: { error: Error; by: string }) => (changedSince(error)
  ? <Note tone="warn" title="Someone else saved first">{by} changed this project while you were typing. Nothing of yours is saved yet. Save again to use yours.</Note>
  : <Note tone="error" title="It was not saved">{error.message}</Note>);

const KEY_MAX = 10;
const keyProblem = (v: string) => {
  if (!/^[A-Z][A-Z0-9]*$/.test(v)) return "Use letters and digits only, and start with a letter, such as OPS.";
  return v.length > KEY_MAX ? "A key can have up to 10 letters and digits." : "";
};

function KeySheet({ id, now, onClose }: { id: string; now: string; onClose: () => void }) {
  const [key, setKey] = useState(now);
  const other = key !== now && !keyProblem(key) ? key : "";
  const user = useKeyUsedBy(id, other);
  const save = useProjectChange((k: string) => setWorkKey(id, k));
  const send = () => {
    if (key === now) {
      toast({ text: "Nothing was changed" });
      return onClose();
    }
    save.mutate(key, {
      onSuccess: () => {
        onClose();
        toastWithUndo(`The key is ${key} now`, () => setWorkKey(id, now), () => void save.refresh());
      },
    });
  };
  return (
    <Sheet
      open
      kind="small"
      title="Change the key"
      dirty={key !== now}
      busy={save.isPending}
      onClose={onClose}
      onSubmit={send}
      failure={save.error && <Note tone="error" title="It was not changed">{save.error.message}</Note>}
      footer={<SheetButtons busy={save.isPending} doing="Changing…" onClose={onClose}>Change it</SheetButtons>}
    >
      <TextField label="Key" required help="1 to 10 letters and digits, starting with a letter." example="OPS" value={key} onChange={(v) => setKey(v.toUpperCase().replace(/[\s-]/g, ""))} check={keyProblem} />
      {other && (
        <Note>{now}-42 becomes <b>{key}-42</b>, and so do all others. Links to the old numbers stop working, also where someone wrote “{now}-42” in a text.</Note>
      )}
      {user && <Note>“{user.name}” uses {key} too. Searching for {key}-42 then finds both.</Note>}
    </Sheet>
  );
}
