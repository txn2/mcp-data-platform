import { useRef, useState } from "react";
import { SearchX, UserPlus, Users } from "lucide-react";

import { toastWithUndo } from "@/api/changes";
import { useSharePersonas } from "@/api/portal/hooks";
import { askTeamChange, setTeam, type Team, type TeamAbove, type TeamChange, type TeamLine, useTeam, useTeamRefresh } from "@/api/portal/hooks/projectTeam";
import type { ProjectRole } from "@/api/portal/hooks/projects";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import { AskSheet } from "../frame/AskSheet";
import { useAsked } from "../frame/useAsked";
import { LeaveQuestion } from "../frame/ProjectMenus";
import { FindBox } from "../parts";
import { mayDo, roleName, toProject, type PartProps } from "../words";
import { useMe } from "../work/usePeople";
import { AddPeopleSheet } from "./AddPeopleSheet";
import { TEAM_HEAD, TeamLineRow, type LineChange } from "./TeamLineRow";
import { LowerQuestion, RemoveQuestion } from "./TeamQuestions";
import { aRole, inOrder, isOnlyLead, lineKey, losesLead, names, rankOf, ROLES, sayTeam, shiftName } from "./teamWords";

const FEW = 25;
/** From here on a list is searched, not read. */
const MANY = 10;
const EVERY = "every";

/** Who is on the project, what each may do, and where that comes from (#3327). */
export function TeamPage(props: PartProps) {
  const team = useTeam(props.project.id);
  if (team.data) return <Loaded {...props} team={team.data} />;
  if (team.isError) return <NotLoaded what="The team" still="Nobody’s access has changed." onRetry={() => void team.refetch()} />;
  return <Card className="px-3.5 py-3"><LoadingRows rows={6} /></Card>;
}

/** Keeps the order the page was opened with, so that a line stays where it is when its role changes. */
function useSteadyOrder(own: TeamLine[]) {
  const order = useRef<string[]>([]);
  const known = new Set(order.current);
  const now = new Set(own.map(lineKey));
  const fresh = inOrder(own).filter((l) => !known.has(lineKey(l)));
  // Those who came since stand first, where they are seen.
  order.current = [...(order.current.length ? fresh.map(lineKey) : inOrder(own).map(lineKey)), ...order.current.filter((k) => now.has(k))].filter((k, i, all) => all.indexOf(k) === i);
  return [...own].sort((a, b) => order.current.indexOf(lineKey(a)) - order.current.indexOf(lineKey(b)));
}

function usePersonaName() {
  const { data } = useSharePersonas();
  return (name: string) => data?.personas.find((p) => p.name === name)?.display_name || name;
}

const without = <V,>(all: Record<string, V>, key: string) => Object.fromEntries(Object.entries(all).filter(([k]) => k !== key));

type Question = { what: "remove" | "leave"; line: TeamLine } | { what: "lower"; line: TeamLine; role: ProjectRole; then?: string };

const sayYours = (what: TeamChange, role: ProjectRole, loses: boolean) => (loses ? `You are ${aRole(what.you?.then.role ?? role)} now` : `Your line says ${roleName(role)} now`);

/** Who else can do more or less than before. */
function sayOthers(what: TeamChange, key: string): string {
  const others = what.shifts.filter((s) => s.email.toLowerCase() !== key && s.then.role);
  const [less, more] = [others.filter((s) => s.less), others.filter((s) => !s.less)].map((l) => names(l.map(shiftName)));
  return `${less ? `. ${less} can do less now` : ""}${more ? `. ${more} can do more now` : ""}`;
}

/** Changing the role of a line: what it would do is asked first, so that nobody gives up their own Lead role unseen. */
function useRoles(project: string, nameOf: (l: TeamLine) => string, onAsk: (q: Question) => void) {
  const [changes, setChanges] = useState<Record<string, LineChange>>({});
  const refresh = useTeamRefresh(project);
  const me = useMe();
  const save = async (line: TeamLine, role: ProjectRole, agreed = false) => {
    const key = lineKey(line);
    setChanges((c) => ({ ...c, [key]: { busy: "Saving…" } }));
    try {
      const edit = { email: line.email, persona: line.persona, role };
      const what = await askTeamChange(project, { set: [edit] });
      if (losesLead(what.you) && !agreed) {
        setChanges((c) => without(c, key));
        return onAsk({ what: "lower", line, role, then: what.you!.then.role });
      }
      await setTeam(project, [edit]);
      await refresh();
      setChanges((c) => without(c, key));
      const loses = losesLead(what.you);
      if (key === me || loses) toast({ text: sayYours(what, role, loses) });
      else toastWithUndo(`${nameOf(line)}: ${roleName(role)}${sayOthers(what, key)}`, () => setTeam(project, [{ ...edit, role: line.role }]), () => void refresh());
    } catch (e) {
      setChanges((c) => ({ ...c, [key]: { failure: `Still ${aRole(line.role)}. ${(e as Error).message}` } }));
    }
  };
  return { changes, save };
}

const ALL_ROLES = { q: "", role: EVERY };

/** The team by a word and a role. */
function useFound(team: Team, nameOf: (l: TeamLine) => string) {
  const [look, setLook] = useState(ALL_ROLES);
  const own = useSteadyOrder(team.own);
  const word = look.q.trim().toLowerCase();
  const fits = (l: TeamLine) => (look.role === EVERY || l.role === look.role) && [nameOf(l), l.email, l.persona].join(" ").toLowerCase().includes(word);
  const narrowed = word !== "" || look.role !== EVERY;
  const above = team.above.map((a) => ({ ...a, lines: inOrder(a.lines).filter(fits) })).filter((a) => a.lines.length > 0 || (!a.open && !narrowed));
  return { look, setLook, narrowed, found: own.filter(fits), above };
}
type Found = ReturnType<typeof useFound>;

function Loaded({ project, location, onNavigate, team }: PartProps & { team: Team }) {
  const me = useMe();
  const personaName = usePersonaName();
  const form = useAsked(location, onNavigate);
  const [asked, setAsked] = useState<Question | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const nameOf = (l: TeamLine) => sayName(l, me, personaName);
  const { changes, save } = useRoles(project.id, nameOf, setAsked);
  const can = mayDo(project.role).lead;
  const found = useFound(team, nameOf);
  const row = (l: TeamLine) => {
    const mine = lineKey(l) === me;
    const only = isOnlyLead(l, team.own) ? `${mine ? "You are" : `${nameOf(l)} is`} the only Lead. Make someone else a Lead first.` : undefined;
    return <TeamLineRow key={lineKey(l)} project={project.id} line={l} me={mine} can={can} only={only} personaName={personaName} change={changes[lineKey(l)]} onRole={(r) => void save(l, r)} onRemove={can || mine ? () => setAsked({ what: mine ? "leave" : "remove", line: l }) : undefined} />;
  };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <Card role="region" aria-labelledby="team-here" className="gap-2 px-3.5 py-3">
        <div className="flex gap-2 max-md:flex-col md:items-start md:justify-between">
          <div className="grid gap-1">
            <h2 id="team-here" ref={heading} tabIndex={-1} className="font-semibold outline-none">On this project <span className="font-normal text-muted-foreground">{sayCount(team.own.length)}</span></h2>
            <InShort team={team} all={project.people} personaName={personaName} />
            {!can && <p className="text-muted-foreground">Only a Lead changes the team. {whomToAsk(team, me)}</p>}
          </div>
          {can && <Button type="button" onClick={() => form.open("person")}><UserPlus aria-hidden />Add people</Button>}
        </div>
        <Lines team={team} found={found} can={can} row={row} />
      </Card>
      {found.above.map((a, i) => <Above key={a.id ?? i} above={a} project={project.id} me={me} second={i > 0} personaName={personaName} onOpen={() => onNavigate(toProject(a.id!, "/team"))} />)}
      <section aria-label="Permissions for each role" className="grid gap-1 px-1">
        <h2 className="font-semibold">Permissions for each role</h2>
        <dl className="grid gap-x-3 gap-y-0.5 md:grid-cols-[5rem_1fr]">{ROLES.map((r) => <div key={r.value} className="contents"><dt className="font-medium">{r.label}</dt><dd className="text-muted-foreground max-md:mb-1">{r.help}</dd></div>)}</dl>
      </section>
      {form.asked === "person" && can && <AddPeopleSheet project={project.id} own={team.own} personaName={personaName} onClose={form.close} onAdded={() => { found.setLook(ALL_ROLES); form.close(); }} />}
      {asked && <Asked asked={asked} project={project} team={team} me={me} name={nameOf(asked.line)} personaName={personaName} onClose={() => setAsked(null)} onRemoved={() => { setAsked(null); heading.current?.focus(); }} onRole={(line, role) => { setAsked(null); void save(line, role, true); }} onNavigate={onNavigate} />}
    </div>
  );
}

function sayName(l: TeamLine, me: string, personaName: (p: string) => string): string {
  if (l.persona) return `Everyone in ${personaName(l.persona)}`;
  return lineKey(l) === me ? "You" : l.name || l.email!;
}

function InShort({ team, all, personaName }: { team: Team; /** Everyone who is on it, by name, through a persona or from a project above, each counted once. */ all: number; personaName: (p: string) => string }) {
  const { people, roles } = sayTeam(team.own);
  const groups = team.own.filter((l) => l.persona && !l.unknown_persona);
  const said = groups.length > 3 ? `${groups.length} personas` : groups.map((g) => `${personaName(g.persona!)} (${sayCount(g.people ?? 0)})`).join(", ");
  const more = groups.length > 0 || team.above.length > 0;
  return <p><b>{people}</b>{roles && `: ${roles}`}.{said && ` Also everyone in ${said}.`}{more && ` With ${team.above.length > 0 ? "the project above" : "them"}, ${plural(all, "person", "people")} can open this project.`}</p>;
}

function Lines({ team, found: { look, setLook, found, above, narrowed }, can, row }: { team: Team; found: Found; can: boolean; row: (l: TeamLine) => React.ReactNode }) {
  const [all, setAll] = useState(false);
  const shown = all || narrowed ? found : found.slice(0, FEW);
  const many = team.own.length + team.above.reduce((n, a) => n + a.lines.length, 0) > MANY;
  return (
    <>
      {many && (
        <div className="flex flex-wrap items-center gap-2">
          <FindBox label="Find a person or persona" value={look.q} onChange={(q) => setLook({ ...look, q })} />
          <Select value={look.role} onValueChange={(role) => setLook({ ...look, role })}>
            <SelectTrigger aria-label="Show"><SelectValue /></SelectTrigger>
            <SelectContent><SelectItem value={EVERY}>Every role</SelectItem>{ROLES.map((r) => <SelectItem key={r.value} value={r.value}>{r.label}s</SelectItem>)}</SelectContent>
          </Select>
        </div>
      )}
      {found.length > 0
        ? <><div aria-hidden className={TEAM_HEAD}><span /><span>Name</span><span>Role</span><span>Added</span></div><ul className="-mt-2">{shown.map(row)}</ul></>
        : <NobodyFits look={look} below={above.some((a) => a.lines.length > 0)} onAll={() => setLook(ALL_ROLES)} />}
      {found.length > shown.length && <Button type="button" variant="outline" className="self-start justify-self-start" onClick={() => setAll(true)}>Show all {sayCount(found.length)}</Button>}
      {team.own.length === 1 && can && !narrowed && <Say icon={Users} small title="You are the only one here">Add the people who work on this. Until you do, only you, administrators and the team of a project above this one can open it.</Say>}
    </>
  );
}

function NobodyFits({ look: { q, role }, below, onAll }: { look: Found["look"]; below: boolean; onAll: () => void }) {
  if (below) return <p role="status" className="text-muted-foreground">Nobody named on this project fits. Someone below does.</p>;
  const word = q.trim().slice(0, 60);
  const said = word ? `Nobody on the team is called “${word}”${role === EVERY ? "" : ` and is ${aRole(role)}`}.` : `Nobody here is ${aRole(role)}.`;
  return <Say icon={SearchX} small title="Nobody fits" actions={<Button type="button" variant="outline" onClick={onAll}>Show everyone</Button>}>{said}</Say>;
}

function Asked({ asked, project, team, me, name, personaName, onClose, onRemoved, onRole, onNavigate }: {
  asked: Question;
  project: PartProps["project"];
  team: Team;
  me: string;
  name: string;
  personaName: (p: string) => string;
  onClose: () => void;
  onRemoved: () => void;
  onRole: (line: TeamLine, role: ProjectRole) => void;
  onNavigate: PartProps["onNavigate"];
}) {
  const { line } = asked;
  if (asked.what === "remove") return <RemoveQuestion project={project.id} line={line} name={name} personaName={personaName} onClose={onClose} onRemoved={onRemoved} />;
  if (asked.what === "lower") return <LowerQuestion line={line} name={name} role={asked.role} then={asked.then} mine={lineKey(line) === me} onClose={onClose} onAct={() => onRole(line, asked.role)} />;
  return isOnlyLead(line, team.own) ? <OnlyLead onClose={onClose} /> : <LeaveQuestion project={project} onClose={onClose} onNavigate={onNavigate} />;
}

/** Whom somebody asks who may not change the team. */
function whomToAsk({ own, above }: Team, me: string): string {
  const leads = [...own, ...above.flatMap((a) => a.lines)].filter((l) => l.email && l.role === "lead" && rankOf(l.counts?.role ?? "lead") === rankOf("lead") && lineKey(l) !== me).map((l) => l.name || l.email!);
  const each = [...new Set(leads)];
  if (each.length === 0) return "";
  return `Ask ${each.length > 3 ? `${each.slice(0, 2).join(", ")} or another Lead` : each.length > 1 ? `${each.slice(0, -1).join(", ")} or ${each[each.length - 1]}` : each[0]}.`;
}

function OnlyLead({ onClose }: { onClose: () => void }) {
  return <AskSheet title="You are the only Lead" no="OK" onClose={onClose}><p>A project needs one person named here who leads it. Make someone else a Lead first.</p></AskSheet>;
}

/** The team of a project above, which has access here too and is changed there. */
function Above({ above, project, me, second, personaName, onOpen }: { above: TeamAbove; project: string; me: string; second: boolean; personaName: (p: string) => string; onOpen: () => void }) {
  const lead = above.lines.find((l) => l.role === "lead" && l.email);
  return (
    <Card role="region" aria-label={above.open ? `From ${above.name}` : "From a project above that you cannot open"} className="gap-2 px-3.5 py-3">
      <div className="flex gap-2 max-md:flex-col md:items-start md:justify-between">
        <div className="grid min-w-0 gap-1">
          <h2 className="font-semibold wrap-anywhere">{above.open ? `From “${above.name}”` : "From a project above that you cannot open"} {above.lines.length > 0 && <span className="font-normal text-muted-foreground">{above.lines.length}</span>}</h2>
          <p className="text-muted-foreground">
            {above.open
              ? `${second ? "Both projects are inside that one, so" : "This project is a sub-project of it, so"} its team also has access. Remove people or change roles in that project.`
              : `Its team is here too. To change something there, ask ${lead ? lead.name || lead.email : "an administrator"}.`}
          </p>
        </div>
        {above.open && <Button type="button" variant="outline" onClick={onOpen}>Open its team</Button>}
      </div>
      {above.lines.length > 0 && <ul>{above.lines.map((l) => <TeamLineRow key={lineKey(l)} project={project} line={l} me={lineKey(l) === me} can={false} personaName={personaName} />)}</ul>}
    </Card>
  );
}
