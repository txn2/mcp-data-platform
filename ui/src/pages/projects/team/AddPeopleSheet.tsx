import { useState } from "react";
import { SheetButtons } from "../parts";
import { Info, Users } from "lucide-react";

import { useSharePersonas } from "@/api/portal/hooks";
import { toastWithUndo } from "@/api/changes";
import { takeOffTeam, useSetTeam, useTeamChange, useTeamRefresh, type LineRef, type Shift, type TeamLine } from "@/api/portal/hooks/projectTeam";
import type { ProjectRole } from "@/api/portal/hooks/projects";
import { useRecipientSource } from "@/components/share/recipients";
import { RadioField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem } from "@/lib/picker";
import { plural } from "@/lib/values";
import { roleName } from "../words";
import { useMe } from "../work/usePeople";
import { aRole, lineKey, losesLead, names, ROLES, sayFrom, shiftName } from "./teamWords";

const COPY = { placeholder: "Search people and personas", guestDetail: "Has never signed in here. They join the team the first time they sign in.", footer: "Someone who has never signed in? Type their whole email address." };
const PERSONA = "persona:";
const refOf = (id: string): LineRef => (id.startsWith(PERSONA) ? { persona: id.slice(PERSONA.length) } : { email: id });

/** Adds people and personas, several at once, all with one role. */
export function AddPeopleSheet({ project, own, personaName, onClose, onAdded }: { project: string; own: TeamLine[]; personaName: (p: string) => string; onClose: () => void; onAdded: () => void }) {
  const [chosen, setChosen] = useState<PickItem[]>([]);
  const [role, setRole] = useState<ProjectRole>("viewer");
  const [sure, setSure] = useState(false);
  const source = useWhom(own);
  const set = chosen.map((i) => ({ ...refOf(i.id), role }));
  const change = useTeamChange(project, { set }, set.length > 0);
  const add = useSetTeam(project);
  const refresh = useTeamRefresh(project);
  const me = useMe();
  const you = set.length > 0 ? change.data?.you : undefined;
  const loses = losesLead(you);
  const warned = sure && loses;
  const send = () => {
    if (loses && !sure) return setSure(true);
    add.mutate(set, {
      onSuccess: () => {
        onAdded();
        toastWithUndo(sayAdded(chosen, role, me), loses ? undefined : () => Promise.all(set.map((l) => takeOffTeam(project, l))), () => void refresh(), "Taken off the team again");
      },
    });
  };
  const n = chosen.length;
  const start = () => { setSure(false); add.reset(); };
  return (
    <Sheet
      open
      title="Add people"
      about="To this project"
      onClose={onClose}
      dirty={n > 0}
      busy={add.isPending}
      onSubmit={send}
      failure={add.isError ? <Note tone="error" title="No one was added">{add.error.message}</Note> : warned && <LessForYou you={you!} from={sayFrom(you!.now, project, personaName)} />}
      footer={<SheetButtons busy={add.isPending} doing="Adding…" onClose={onClose}>{warned ? "Add anyway" : sayAdd(chosen, role)}</SheetButtons>}
    >
      <PickManyField
        label="Who"
        help="Several at once. A persona is a set of people with the same access. Administrators manage personas."
        required
        missing="Choose at least one person or persona."
        source={source}
        value={chosen.map((i) => i.id)}
        onChange={(_, items) => { setChosen(items); start(); }}
        note={change.data && n > 0 && <Effect shifts={change.data.shifts} more={change.data.total} adds={change.data.adds} persona={set.some((l) => l.persona)} project={project} personaName={personaName} mine={me} />}
      />
      <RadioField label="What they may do" required value={role} onChange={(r) => { setRole(r); setSure(false); }} options={ROLES} />
    </Sheet>
  );
}

/** Whom one can add. Who is on the team already is shown, with the reason. */
function useWhom(own: TeamLine[]) {
  const personas = useSharePersonas().data?.personas ?? [];
  const why = new Map([
    ...personas.filter((p) => p.external).map((p) => [`g:${p.name}`, "Outside your organization"] as const),
    ...own.map((l) => [l.email ? `p:${l.email.toLowerCase()}` : `g:${l.persona}`, "On the team"] as const),
  ]);
  return useRecipientSource(personas, COPY, { why: (key) => why.get(key) });
}

function sayAdded(chosen: PickItem[], role: ProjectRole, me: string): string {
  const several = chosen.length > 1;
  const are = several || chosen[0]!.id === me;
  return `${names(chosen.map((i) => (i.id === me ? "You" : i.name)))} ${are ? "are" : "is"} on the team as ${roleName(role)}${several ? "s" : ""}`;
}

/** "Add 1 person as Member", "Add 3 as Members" */
function sayAdd(chosen: PickItem[], role: ProjectRole): string {
  const [one, ...more] = chosen;
  if (!one) return "Add";
  if (more.length) return `Add ${chosen.length} as ${roleName(role)}s`;
  return `Add ${refOf(one.id).email ? "1 person" : "1 persona"} as ${roleName(role)}`;
}

const LessForYou = ({ you, from }: { you: Shift; from: string }) => <Note tone="warn" title={`You would be ${aRole(you.then.role)} here`}>A role on this project counts before the one you have {from || "now"}. You could no longer change the team. Only another Lead can change this back.</Note>;

const MOST = 4;

/** What adding them does, before it is done. */
function Effect({ shifts, more, adds, persona, project, personaName, mine }: { shifts: Shift[]; more: number; adds: number; persona: boolean; project: string; personaName: (p: string) => string; mine: string }) {
  const say = (s: Shift) => {
    const you = lineKey(s) === mine;
    const from = sayFrom(s.now, project, personaName);
    return <>{s.less && <b>Less than now: </b>}{you ? "You are" : `${shiftName(s)} is`} {aRole(s.now.role)} here{from && `, ${from}`}. As {roleName(s.then.role ?? "")}, {you ? "you" : "they"} could do {s.less ? "less" : "more"}.</>;
  };
  return (
    <span className="grid gap-1" role="status">
      {adds > 0 && <span className="flex gap-1.5"><Users aria-hidden className="mt-0.5 size-3.5 shrink-0" /><span>{plural(adds, "person gets", "people get")} in{persona && ", and everyone who joins the persona later"}.</span></span>}
      {shifts.slice(0, MOST).map((s) => <span key={s.email} className="flex gap-1.5"><Info aria-hidden className="mt-0.5 size-3.5 shrink-0" /><span className="wrap-anywhere">{say(s)}</span></span>)}
      {more > MOST && <span>{more - MOST} more could do more or less than now. Their lines say so afterwards.</span>}
    </span>
  );
}
