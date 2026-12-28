import { FolderKanban } from "lucide-react";

import type { ServerList } from "@/api/list";
import { useHomeList } from "@/api/portal/hooks/homeList";
import { PROJECTS, type ProjectRow } from "@/api/portal/hooks/projectHeader";
import { ROLE_NAMES, toProject } from "@/pages/projects/words";
import { sayNumber } from "@/lib/values";
import { Row, Rows } from "../Part";
import { sayChanged } from "../words";
import type { Settings, Widget } from "./contract";

const ROLES: Record<string, string[]> = { mine: ["lead", "member", "viewer"], lead: ["lead"], all: [] };
const ORDERS: Record<string, string> = { opened: "-opened", updated: "-updated", late: "-late", name: "name" };

const sayRole = (role: string) => (role === "lead" ? "You lead it" : role && role !== "admin" ? ROLE_NAMES[role] : undefined);

const lineOf = (p: ProjectRow): string => {
  const above = p.path?.[p.path.length - 1];
  return [above && `In ${above.name}`, sayRole(p.role), sayChanged(p.updated_at)].filter(Boolean).join(" · ");
};

/** "14 open", and the late ones below it in red. */
const Work = ({ of: { open, late } }: { of: ProjectRow }) => (
  <>
    {sayNumber(open)} open
    {late > 0 && <span className="block text-destructive">{sayNumber(late)} late</span>}
  </>
);

/** The projects a person works in, with what is open and late in each (#3663). */
export const projects: Widget<ServerList<ProjectRow>> = {
  useRead: ({ show, sort, n }: Settings, on) =>
    useHomeList<ProjectRow>({
      section: PROJECTS,
      path: "/projects/list",
      query: [["f.status", "active"], ...ROLES[String(show)]!.map((role): [string, string] => ["f.role", role]), ["sort", ORDERS[String(sort)]!], ["per_page", Number(n)]],
      on,
    }),
  count: ({ items }) => items.length,
  link: { label: "All projects", to: "/projects" },
  none: ({ show }) => (show === "lead" ? "You do not lead a project." : "You are not on a project yet."),
  Show: ({ data, settings, onNavigate }) => (
    <Rows>
      {data.items.map((p) => (
        <Row key={p.id} icon={FolderKanban} name={p.name} line={lineOf(p)} end={settings.counts ? <Work of={p} /> : undefined} to={toProject(p.id)} onNavigate={onNavigate} />
      ))}
    </Rows>
  ),
};
