import { useState } from "react";
import { Ban, Clock, Globe, IdCard, Info, Pencil, Trash2, User, Users } from "lucide-react";

import { useName } from "@/api/portal/hooks/names";
import { useTeamPeople, type AccessEntry } from "@/api/sites/access";
import type { Site } from "@/api/sites/site";
import { Person } from "@/components/patterns/Person";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { KindPicture, PersonPicture } from "@/components/ui/values";
import { sayAddress } from "@/lib/person";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { useNameOf } from "../frame/SiteHead";
import { Quiet } from "../parts";
import { asSentence } from "../words";
import { entryName, lowered, sayCan, sayWhy } from "./accessWords";
import { usePersonaName } from "./usePersonaName";

export type RowAct = "owner" | "change" | "check" | "remove";

const PICTURES = { persona: IdCard, organization: Globe, team: Users };

/** One line of the access list: a person, a persona, a team or the organization. */
export function AccessRow({ site, entry: e, onAct }: { site: Site; entry: AccessEntry; onAct: (what: RowAct, entry: AccessEntry) => void }) {
  const known = useName(e.email ?? "");
  const said = useNameOf(e.email);
  const personaName = usePersonaName();
  const title = e.persona ? personaName(e.persona) : asSentence(entryName(e, said, personaName));
  return (
    <li className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-start gap-x-3 gap-y-1 border-b px-3.5 py-3 last:border-b-0 md:grid-cols-[auto_minmax(0,3fr)_minmax(0,1fr)_auto]">
      <Picture entry={e} name={known} />
      <div className="grid min-w-0 content-start gap-0.5">
        <b className="font-semibold wrap-anywhere">{title}</b>
        <About entry={e} named={Boolean(known) || said === "you"} />
        <Account entry={e} />
        {(e.also ?? []).length > 0 && <Quiet>Also gets access another way: {e.also!.map((w) => `${lowered(sayWhy(w, personaName))} (${lowered(sayCan(w))})`).join("; ")}.</Quiet>}
        {e.kind === "team" && e.project_name && e.project_id && <Team site={site.name} project={e.project_id} />}
      </div>
      <span className="wrap-anywhere max-md:col-start-2 max-md:row-start-2">{sayCan(e)}</span>
      <span className="max-md:col-start-3 max-md:row-start-1"><Menu site={site} entry={e} title={title} onAct={onAct} /></span>
    </li>
  );
}

function Picture({ entry: e, name }: { entry: AccessEntry; name?: string }) {
  if (e.email) return <PersonPicture name={name} email={e.email} size="large" />;
  return <KindPicture icon={PICTURES[e.kind as keyof typeof PICTURES] ?? Users} size="large" />;
}

function sayGroup(e: AccessEntry): string {
  const people = e.people === undefined ? "" : plural(e.people, "person", "people");
  if (e.kind === "organization") return `Everyone who can sign in here with an account of the organization${people && `, ${people}`}`;
  if (e.kind === "persona") return `${people ? `${people} ${e.people === 1 ? "has" : "have"} this persona. ` : ""}Someone who gets the persona later gets access too.`;
  return `${people ? `${people}. ` : ""}${e.level === "manage" ? "Leads and Members can manage. Viewers can view." : "Someone who joins the team later gets access too."}`;
}

function About({ entry: e, named }: { entry: AccessEntry; named: boolean }) {
  if (!e.email) return <Quiet>{sayGroup(e)}</Quiet>;
  return named ? <Quiet className="wrap-anywhere">{sayAddress(e.email)}</Quiet> : null;
}

/** What is special about the account of a person. */
function Account({ entry: e }: { entry: AccessEntry }) {
  const marks: [string, typeof Clock, string][] = [];
  if (e.not_signed_in) marks.push(["Has not signed in yet", Clock, "text-muted-foreground"]);
  if (e.external) marks.push(["Outside the organization", Globe, "text-muted-foreground"]);
  if (e.closed) marks.push(["Account closed. This person cannot sign in.", Ban, "text-warn"]);
  if (marks.length === 0) return null;
  return <span className="flex flex-wrap gap-x-3 gap-y-0.5">{marks.map(([text, Icon, look]) => <span key={text} className={`inline-flex items-center gap-1.25 ${look}`}><Icon aria-hidden className="size-3.5 shrink-0" />{text}</span>)}</span>;
}

const ROLES: Record<string, string> = { lead: "Lead", member: "Member", viewer: "Viewer" };
const FEW = 8;

/** The people of a project, read when they are asked for. */
function Team({ site, project }: { site: string; project: string }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="grid max-w-120 gap-1.5">
      <div><Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide the people" : "Show the people"}</Button></div>
      {open && <TeamPeople site={site} project={project} />}
    </div>
  );
}

function TeamPeople({ site, project }: { site: string; project: string }) {
  const [all, setAll] = useState(false);
  const read = useTeamPeople(site, project, true);
  if (read.isError) return <NotLoaded small what="The team" onRetry={() => void read.refetch()} />;
  if (!read.data) return <Loading label="Loading the team"><LoadingRows rows={3} /></Loading>;
  const people = read.data.items;
  return (
    <>
      <ul aria-label="People of the team" className="divide-y border-y">
        {people.slice(0, all ? undefined : FEW).map((p) => <li key={p.email} className="flex items-center justify-between gap-3 py-1.5"><Person email={p.email} /><Quiet>{ROLES[p.role] ?? p.role}</Quiet></li>)}
      </ul>
      {people.length > FEW && !all && <div><Button type="button" variant="link" className="-ml-1 px-1" onClick={() => setAll(true)}>Show all {people.length} people</Button></div>}
    </>
  );
}

const ONLY_OWNER = "Only the owner or an administrator can change who manages the site";

/** Why the reader cannot change it, as the server would refuse: a manager here not even their own entry. */
function whyNot(site: Site, e: AccessEntry): string | undefined {
  return !site.permissions.own && e.level === "manage" ? ONLY_OWNER : undefined;
}

function Menu({ site, entry: e, title, onAct }: { site: Site; entry: AccessEntry; title: string; onAct: (what: RowAct, entry: AccessEntry) => void }) {
  const mine = useAuthStore((s) => s.user?.email)?.toLowerCase() === (e.email ?? "").toLowerCase();
  const label = `More for ${title}`;
  if (e.kind === "owner") return site.permissions.own && <ActionMenu label={label} groups={[[{ id: "owner", label: "Change the owner…", icon: User, onSelect: () => onAct("owner", e) }]]} />;
  const reason = whyNot(site, e);
  const change: Action[] = e.closed ? [] : [{ id: "change", label: "Change access…", icon: Pencil, reason, onSelect: () => onAct("change", e) }];
  const check: Action[] = e.email ? [{ id: "check", label: "Show all reasons for access…", icon: Info, onSelect: () => onAct("check", e) }] : [];
  return <ActionMenu label={label} groups={[[...change, ...check]]} destructive={[{ id: "remove", label: mine ? "Remove my access…" : "Remove access…", icon: Trash2, reason, onSelect: () => onAct("remove", e) }]} />;
}
