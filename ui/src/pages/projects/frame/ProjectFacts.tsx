import { ChevronDown, FolderKanban, List, Users } from "lucide-react";

import type { ProjectHeader } from "@/api/portal/hooks/projectHeader";
import { sayValue } from "@/components/attributes/attributeList";
import { Button } from "@/components/ui/button";
import { plural } from "@/lib/values";
import { leadNames, mayDo, toProject, type Navigate } from "../words";
import { TextMenu } from "./TextMenu";

const SHOWN = 3;
const SUBS = 8;
const LINK = "-ml-1 px-1 font-normal no-underline hover:underline md:h-6.5";

const CAN = {
  lead: ["You are a Lead", "You can change everything here: its details, its team, its work and what belongs to it."],
  member: ["You are a Member", "You can add and change work, pages, files and links, what the project is for and its attributes, and start sub-projects. Its name, its place, its team and archiving are for the Leads."],
  viewer: ["You are a Viewer", "You can read everything here and answer. To change something, ask a Lead to make you a Member."],
  admin: ["You are not on the team", "You can open it because you are an administrator, and you can change everything here."],
} as const;

const roleOf = (p: ProjectHeader) => (p.role || "admin") as keyof typeof CAN;

/** Where the reader's role comes from, when that is not their own name on this team. */
function sayThrough({ you, id }: ProjectHeader): { short: string; long: string } | null {
  if (you.persona) return { short: `, through the persona ${you.persona}`, long: `Everyone with the persona ${you.persona} is on the team.` };
  if (you.hidden_above) return { short: ", through a project above", long: "You are on the team of a project above this one, and its team is on this project too." };
  if (you.project_name && you.project_id !== id) return { short: `, through “${you.project_name}”`, long: `You are on the team of “${you.project_name}”, and its team is on this project too.` };
  return null;
}

function Role({ project, onNavigate }: { project: ProjectHeader; onNavigate: Navigate }) {
  const role = roleOf(project);
  const [title, can] = CAN[role];
  const through = role === "admin" ? null : sayThrough(project);
  return (
    <TextMenu
      text={<><span className="truncate">{title}{through?.short}</span><ChevronDown aria-hidden className="size-3.5" /></>}
      heading={<>{can}{through && ` ${through.long}`}</>}
      groups={[[{ id: "team", label: mayDo(project.role).write ? "See the team" : "See who the Leads are", icon: Users, onSelect: () => onNavigate(toProject(project.id, "/team")) }]]}
    />
  );
}

function SubProjects({ project: { id, sub_projects: subs }, onNavigate }: { project: ProjectHeader; onNavigate: Navigate }) {
  if (subs.length === 0) return null;
  const open = subs.slice(0, SUBS).map((s) => ({ id: s.id, label: s.name, icon: FolderKanban, hint: s.status === "archived" ? "Archived" : undefined, onSelect: () => onNavigate(toProject(s.id)) }));
  const all = subs.length > SUBS ? [{ id: "all", label: `All ${subs.length}`, icon: List, onSelect: () => onNavigate(`/projects?${new URLSearchParams({ "f.parent": id })}`) }] : [];
  return <TextMenu text={<>{plural(subs.length, "sub-project")}<ChevronDown aria-hidden className="size-3.5" /></>} groups={[open, all]} />;
}

/** What the reader may do, who leads it, what is below it, and the first of its attributes. */
export function ProjectFacts({ project, short, onNavigate }: { project: ProjectHeader; /** On a phone only the Overview has room for all of it. */ short: boolean; onNavigate: Navigate }) {
  const { leads, attributes = [] } = project;
  const held = attributes.flatMap((g) => g.attributes.filter((a) => a.values.length > 0));
  const names = leadNames(leads, 2);
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-0.5">
      <Role project={project} onNavigate={onNavigate} />
      <span className="flex min-w-0 max-w-full items-center gap-1">
        <span className="shrink-0 text-muted-foreground">Led by</span>
        <span className="truncate" title={names}>{names || "nobody yet"}</span>
        {leads.length > 2 && <Button type="button" variant="link" className={LINK} onClick={() => onNavigate(toProject(project.id, "/team"))}>and {leads.length - 2} more</Button>}
      </span>
      {!short && <SubProjects project={project} onNavigate={onNavigate} />}
      {!short && held.slice(0, SHOWN).map((a) => {
        const text = a.values.map((v) => (v.hidden ? "One you cannot see" : sayValue(a, v.text ?? ""))).join(", ");
        return <span key={a.key} className="flex min-w-0 max-w-70 gap-1"><span className="shrink-0 text-muted-foreground">{a.label}</span><span className="truncate" title={text}>{text}</span></span>;
      })}
      {!short && held.length > SHOWN && <Button type="button" variant="link" className={LINK} onClick={() => onNavigate(toProject(project.id, "/details"))}>{held.length - SHOWN} more</Button>}
    </div>
  );
}
