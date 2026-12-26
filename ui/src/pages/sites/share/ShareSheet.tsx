import { useState } from "react";
import { useQueries } from "@tanstack/react-query";
import { FolderKanban } from "lucide-react";

import { useSharePersonas } from "@/api/portal/hooks";
import { personAccess, useShareSite, useSiteProjects, type PersonAccess, type SharedItem, type ShareWith, type SiteLevel } from "@/api/sites/access";
import { useSiteDone } from "@/api/sites/base";
import type { Site } from "@/api/sites/site";
import { CheckField, SegmentField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { TextAreaField } from "@/components/ui/text-field";
import { useRecipientSource } from "@/components/share/recipients";
import type { PickItem } from "@/lib/picker";
import { listed } from "@/lib/peopleWords";
import { plural } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import type { DialogProps } from "../frame/dialogs";
import { useSiteDialog } from "../frame/dialogs";
import { quoted } from "../words";
import { Levels } from "./Levels";
import { SharedResult, type Sent } from "./SharedResult";

// Giving people, a persona or the team of a project access to a site (#3387).

const MOST = 50;
const PERSONA = "persona:";
const isPersona = (id: string) => id.startsWith(PERSONA);

/** What somebody can do already, in words. */
function hadOf(a: PersonAccess) {
  if (a.reasons.some((r) => r.kind === "owner")) return "owner";
  return a.level === "manage" ? "can manage the site" : `can view ${listed(a.environments)}`;
}

/** Of the people that were chosen, those who can open the site already. */
function useAlready(site: Site, chosen: PickItem[]) {
  const asked = useQueries({ queries: chosen.filter((c) => !isPersona(c.id) && !c.fresh).map((c) => personAccess(site.name, c.id)) });
  return new Map(asked.flatMap(({ data }): [string, PersonAccess][] => (data?.level ? [[data.email.toLowerCase(), data]] : [])));
}

export function ShareSheet(props: DialogProps) {
  const [sent, setSent] = useState<Sent | null>(null);
  if (sent) return <SharedResult {...props} {...sent} onAgain={setSent} />;
  return <ShareForm {...props} onSent={setSent} />;
}

type With = "people" | "team";

interface Letter { notify: boolean; message: string }
type Whom = { who: PickItem[] } | { project: string };
interface Right { level: SiteLevel; environments: string[] }

/** Only the answer of a share that did all that was asked is told at the bottom of the page. */
const isPlain = (items: SharedItem[]) => items.every((i) => i.ok && !i.not_signed_in && (i.told || i.kind === "team"));

function bodyFor(right: Right, to: Whom, letter: Letter): ShareWith {
  const { level } = right;
  const environments = level === "view" ? right.environments : [];
  if ("project" in to) return { emails: [], personas: [], project: to.project, level, environments, notify: false, message: "" };
  const personas = to.who.filter((w) => isPersona(w.id)).map((w) => w.id.slice(PERSONA.length));
  return { emails: to.who.filter((w) => !isPersona(w.id)).map((w) => w.id), personas, project: "", level, environments, notify: letter.notify, message: letter.notify ? letter.message.trim() : "" };
}

function ShareForm({ site, asked, onClose, onSent }: DialogProps & { onSent: (sent: Sent) => void }) {
  const ask = useSiteDialog();
  const [to, setTo] = useState<With>("people");
  const [who, setWho] = useState(chosenFirst(asked));
  const projects = useProjects(site.name);
  const [picked, setPicked] = useState<string | null>(null);
  const project = picked ?? onlyOne(projects);
  const [right, setRight] = useState<Right>({ level: "view", environments: [firstOpen(site, asked)] });
  const [letter, setLetter] = useState<Letter>({ notify: true, message: "" });
  const share = useShareSite(site.name);
  const done = useSiteDone(site.name);
  const people = to === "people";
  const nothing = !people && projects.length === 0;
  const names = new Map(who.map((w) => [w.id, w.name]));
  const whom = people ? { who } : { project: project ?? "" };
  const act = nothing ? "Add to a project…" : actFor(whom);
  const send = () => {
    if (nothing) return ask({ kind: "project" });
    const body = bodyFor(right, whom, letter);
    share.mutate(body, {
      onSuccess: ({ items, undo }) => {
        if (!isPlain(items)) return onSent({ asked: body, items, undo, names });
        onClose();
        done(sayShared(items, names, projects), undo);
      },
    });
  };
  return (
    <FormSheet title={`Share ${quoted(site.name)}`} act={act} acting="Sharing…" fault="Nothing was shared" dirty={who.length + letter.message.length > 0} busy={share.isPending} error={share.error} onSubmit={send} onClose={onClose}>
      <SegmentField label="Share with" value={to} onChange={setTo} options={[{ value: "people", label: "People and personas" }, { value: "team", label: "Team of a project" }]} />
      {people ? <People site={site} who={who} level={right.level} onWho={setWho} /> : <TeamOf projects={projects} project={project} onProject={setPicked} />}
      {!nothing && <Levels site={site} team={!people} level={right.level} onLevel={(level) => setRight({ ...right, level })} environments={right.environments} onEnvironments={(environments) => setRight({ ...right, environments })} />}
      {people && <LetterFields value={letter} onChange={setLetter} />}
    </FormSheet>
  );
}

const useProjects = (site: string) => useSiteProjects(site).data?.projects ?? [];
const firstOpen = (site: Site, asked: DialogProps["asked"]) => asked.environment ?? site.environments[0]!.name;
const onlyOne = (projects: { id: string }[]) => (projects.length === 1 ? projects[0]!.id : null);
const chosenFirst = ({ person }: DialogProps["asked"]): PickItem[] => (person ? [{ id: person.email, name: person.name, email: person.email }] : []);

function LetterFields({ value, onChange }: { value: Letter; onChange: (value: Letter) => void }) {
  return (
    <>
      <CheckField label="Send an email with the link" value={value.notify} onChange={(notify) => onChange({ ...value, notify })} />
      {value.notify && <TextAreaField label="Message in the email" max={500} value={value.message} onChange={(message) => onChange({ ...value, message })} />}
    </>
  );
}

const actFor = (to: Whom) => ("who" in to && to.who.length > 1 ? `Share with ${to.who.length}` : "Share");

function People({ site, who, level, onWho }: { site: Site; who: PickItem[]; level: SiteLevel; onWho: (who: PickItem[]) => void }) {
  const already = useAlready(site, who);
  const personas = useSharePersonas().data?.personas ?? [];
  const source = useRecipientSource(personas, { placeholder: "Search people and personas, or type an email address", guestDetail: "Has not signed in here yet", footer: "For someone who has not signed in here yet, type the whole email address." }, {
    why: (key) => (key === `p:${site.owner_email.toLowerCase()}` ? "Owns the site" : undefined),
  });
  return (
    <>
      <PickManyField label="People and personas" required missing="Choose a person or a persona." source={source} value={who.map((w) => w.id)} known={who} onChange={(_, items) => onWho(items)} limit={(items) => problemOf(items, level)} />
      <AboutChosen chosen={who} already={already} />
    </>
  );
}

function TeamOf({ projects, project, onProject }: { projects: { id: string; name: string }[]; project: string | null; onProject: (project: string | null) => void }) {
  if (projects.length === 0) return <p>This site is not in a project yet. Add it to a project first, then share it with the team.</p>;
  const chosen = projects.find((p) => p.id === project);
  return (
    <>
      <PickOneField label="Project" required missing="Choose a project." source={{ word: ["project", "projects"], placeholder: "Search the projects of this site", items: projects.map((p) => ({ id: p.id, name: p.name, icon: FolderKanban })) }} value={project} onChange={onProject} />
      {chosen && <p className="text-muted-foreground">Everyone on the team of {quoted(chosen.name)} gets access, also people who join the team later. People who leave the team lose this access.</p>}
    </>
  );
}

function sayShared(items: SharedItem[], names: Map<string, string>, projects: { id: string; name: string }[]) {
  const [one] = items;
  if (one?.kind === "team") return `Shared with the team of ${quoted(projects.find((p) => p.id === one.id)?.name ?? "the project")}`;
  const name = one && (names.get(one.kind === "persona" ? PERSONA + one.id : one.id) ?? one.id);
  return items.length === 1 ? `Shared with ${name}. An email was sent` : `Shared with ${items.length}. Emails were sent`;
}

/** What is wrong with who was chosen, for this kind of access. */
function problemOf(items: PickItem[], level: SiteLevel): string {
  if (items.length > MOST) return `You can share with up to ${MOST} people and personas at once. Remove ${items.length - MOST}.`;
  const personas = items.filter((i) => isPersona(i.id));
  return level === "manage" && personas.length > 0 ? `Personas cannot manage a site. Remove ${listed(personas.slice(0, 3).map((p) => quoted(p.name)))}${personas.length > 3 ? ` and ${personas.length - 3} more` : ""}, or choose “Can view”.` : "";
}

function AboutChosen({ chosen, already }: { chosen: PickItem[]; already: Map<string, PersonAccess> }) {
  const personas = chosen.filter((c) => isPersona(c.id));
  const had = chosen.filter((c) => already.has(c.id));
  const fresh = chosen.filter((c) => c.fresh);
  return (
    <div className="grid gap-1 text-muted-foreground wrap-anywhere empty:hidden">
      {personas.length > 0 && <p>{sayPersonas(personas)}</p>}
      {had.length > 0 && <p>{had.length === 1 ? `${had[0]!.name} already has access: ${hadOf(already.get(had[0]!.id)!)}` : `${had.length} of them already have access`}. Your choice below replaces it.</p>}
      {fresh.length > 0 && <p>{sayFresh(fresh)} Check the spelling.</p>}
    </div>
  );
}

function sayPersonas(personas: PickItem[]): string {
  const [who, what] = personas.length === 1 ? [`the persona ${quoted(personas[0]!.name)}`, "it"] : [`one of the ${personas.length} personas`, "one of them"];
  return `Everyone with ${who} gets access, also people who get ${what} later.`;
}

function sayFresh(fresh: PickItem[]): string {
  if (fresh.length === 1) return `${fresh[0]!.name} has not signed in here yet. This person gets access at the first sign-in with this address.`;
  return `${plural(fresh.length, "person", "people")} have not signed in here yet. They get access at their first sign-in with these addresses.`;
}
