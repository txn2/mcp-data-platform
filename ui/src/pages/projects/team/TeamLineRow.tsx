import { useState } from "react";
import { IdCard, LoaderCircle, LogOut, Mail, X } from "lucide-react";

import { usePersonaPeople, type TeamLine } from "@/api/portal/hooks/projectTeam";
import type { ProjectRole } from "@/api/portal/hooks/projects";
import { AccessRoleMenu } from "@/components/ui/access-role";
import { Button, IconButton } from "@/components/ui/button";
import { LoadingRows, Note } from "@/components/ui/say";
import { KindPicture, PersonPicture } from "@/components/ui/values";
import { isUnconfirmed, sayAddress } from "@/lib/person";
import { plural, sayCount, sayDate } from "@/lib/values";
import { PersonName } from "../parts";
import { roleName } from "../words";
import { aRole, lineKey, ROLES, sayFrom } from "./teamWords";

const GRID = "grid grid-cols-[2rem_minmax(0,1fr)_2.75rem] items-center gap-x-2.5 gap-y-1.5 md:grid-cols-[2rem_minmax(0,1fr)_8rem_12rem_2rem]";
export const TEAM_HEAD = `${GRID} text-xs text-muted-foreground max-md:hidden`;

export interface LineChange {
  busy?: string;
  /** Why the last change of it did not work. */
  failure?: string;
}

/** One person or persona on the team: what they may do, and where that comes from. */
export function TeamLineRow({ project, line, me, can, only, personaName, change = {}, onRole, onRemove }: {
  project: string;
  line: TeamLine;
  me: boolean;
  /** The reader changes this team. */
  can: boolean;
  /** Why the role of the only Lead stays. */
  only?: string;
  personaName: (p: string) => string;
  change?: LineChange;
  onRole?: (role: ProjectRole) => void;
  onRemove?: () => void;
}) {
  const plain = plainName(line, personaName);
  const [open, setOpen] = useState(false);
  return (
    <li className="border-b py-2 last:border-b-0" aria-busy={change.busy ? true : undefined}>
      <div className={GRID}>
        <Picture line={line} />
        <div className="min-w-0 wrap-anywhere max-md:col-span-2">
          <Name line={line} me={me} personaName={personaName} />
          <div className="text-muted-foreground"><Under line={line} project={project} personaName={personaName} open={open} onOpen={() => setOpen(!open)} /></div>
        </div>
        <div className="max-md:col-start-2">
          {onRole && can && !line.unknown_persona
            ? <AccessRoleMenu label={me ? "Your role" : `Role of ${plain}`} roles={ROLES} value={line.role} fixed={only} onChange={(r) => onRole(r as ProjectRole)} className="w-full justify-between" />
            : roleName(line.role)}
        </div>
        <div className="text-muted-foreground max-md:col-start-2 max-md:row-start-3 md:text-sm"><Added line={line} busy={change.busy} /></div>
        {onRemove && <Remove me={me} name={plain} focus={`remove-${lineKey(line)}`} busy={Boolean(change.busy)} onRemove={onRemove} />}
      </div>
      {change.failure && <div role="alert" className="pt-1.5 md:pl-10.5"><Note tone="error">{change.failure}</Note></div>}
      {open && <InPersona project={project} persona={line.persona!} total={line.people} />}
    </li>
  );
}

const plainName = (l: TeamLine, personaName: (p: string) => string) => (l.persona ? `everyone in ${personaName(l.persona)}` : l.name || l.email!);

function Added({ line, busy }: { line: TeamLine; busy?: string }) {
  if (busy) return <span role="status" className="flex items-center gap-1.5"><LoaderCircle aria-hidden className="size-4 motion-safe:animate-spin" />{busy}</span>;
  if (!line.added_at) return null;
  return <>{sayDate(new Date(line.added_at))}{line.added_by && <>, by <PersonName email={line.added_by} you="you" /></>}</>;
}

function Remove({ me, name, focus, busy, onRemove }: { me: boolean; name: string; focus: string; busy: boolean; onRemove: () => void }) {
  const Icon = me ? LogOut : X;
  return <IconButton label={me ? "Leave the project" : `Remove ${name}`} variant="ghost" data-focus={focus} className="max-md:col-start-3 max-md:row-start-2" disabled={busy} onClick={onRemove}><Icon aria-hidden /></IconButton>;
}

function Picture({ line }: { line: TeamLine }) {
  if (line.persona) return <KindPicture icon={IdCard} size="large" />;
  return line.never_signed_in ? <KindPicture icon={Mail} size="large" /> : <PersonPicture name={line.name} email={line.email!} size="large" />;
}

function Name({ line, me, personaName }: { line: TeamLine; me: boolean; personaName: (p: string) => string }) {
  if (line.unknown_persona) return <div><span className="text-muted-foreground">Persona</span> <b className="font-semibold">{line.persona}</b></div>;
  if (line.persona) return <div>Everyone in <b className="font-semibold">{personaName(line.persona)}</b></div>;
  return <div className="font-semibold">{me ? "You" : <bdi>{line.name || line.email}</bdi>}</div>;
}

function Under({ line, project, personaName, open, onOpen }: { line: TeamLine; project: string; personaName: (p: string) => string; open: boolean; onOpen: () => void }) {
  if (line.unknown_persona) return <>This persona was deleted, so this line gives nobody access.</>;
  const see = open ? "Hide them" : "See who";
  return (
    <>
      {line.persona
        ? <>{plural(line.people ?? 0, "person", "people")} <Button type="button" variant="link" size="text" aria-expanded={open} aria-label={`${see} is in ${personaName(line.persona)}`} onClick={onOpen}>{see}</Button></>
        : <PersonUnder line={line} />}
      {line.counts?.role && line.counts.role !== line.role && <span className="block text-foreground">{sayCounts(line, project, personaName)}</span>}
    </>
  );
}

function PersonUnder({ line }: { line: TeamLine }) {
  if (line.never_signed_in) return "Has never signed in here";
  if (!line.name || line.name === line.email) return "Has not set a name";
  if (line.email && isUnconfirmed(line.email)) return sayAddress(line.email);
  return <a className="rounded-sm outline-none max-md:-my-3 max-md:inline-block max-md:py-3 hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring" href={`mailto:${line.email}`}>{line.email}</a>;
}

/** Which role counts, when it is not the one on this line. */
function sayCounts({ counts }: TeamLine, project: string, personaName: (p: string) => string) {
  const from = sayFrom(counts!, project, personaName);
  return `Is ${aRole(counts!.role)} here${from ? `, ${from}` : ", as named on this project"}. That role counts.`;
}

const FEW = 8;

function InPersona({ project, persona, total = 0 }: { project: string; persona: string; total?: number }) {
  const { data, isError } = usePersonaPeople(project, persona, true);
  const [all, setAll] = useState(false);
  if (isError) return <p role="alert" className="py-1.5 md:pl-10.5">The names could not be loaded. Close this and open it again.</p>;
  if (!data) return <div className="md:pl-10.5"><LoadingRows rows={2} /></div>;
  const shown = all ? data.people : data.people.slice(0, FEW);
  const hidden = data.people.length - shown.length;
  const rest = Math.max(total, data.total) - data.people.length;
  return (
    <div className="grid gap-1.5 pt-2 md:pl-10.5">
      {data.people.length > 0
        ? <ul className="flex flex-wrap gap-x-4 gap-y-1.5">{shown.map((p) => <li key={p.email} className="flex min-w-0 items-center gap-1.5"><PersonPicture name={p.name} email={p.email} /><PersonName email={p.email} /></li>)}</ul>
        : <p className="text-muted-foreground">None of them has signed in yet.</p>}
      {hidden > 0 && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setAll(true)}>Show {hidden} more</Button>}
      {hidden === 0 && rest > 0 && data.people.length > 0 && <p className="text-muted-foreground">And {sayCount(rest)} more.</p>}
      <p className="text-muted-foreground">An administrator decides who is in a persona. When someone joins it, they are on this project at once.</p>
    </div>
  );
}
