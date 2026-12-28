import { CircleX, Eye, FolderPlus, Pause, Play, User } from "lucide-react";

import type { ListedAutomation } from "@/api/automations/types";
import type { Action } from "@/components/ui/action-menu";
import type { ListColumn, ListRow } from "@/components/ui/list";
import { StatusMark } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { linkTo, toAutomation, toRun, type Base } from "../routes";
import { OWNERS_ONLY, titleOf, type Navigate } from "../words";
import { Quiet, TwoLines } from "../parts/cells";
import { lookedAt, markOf, sayLast, sayStarts } from "./listWords";
import { sayWhen } from "@/lib/values";

type Names = (email: string) => string;

const orNone = (text: string) => (text ? text : <Quiet>None</Quiet>);
const projectsOf = (a: ListedAutomation) => a.projects.map((p) => p.name).join(", ");

/** What each column says. A column is called what the server sorts by. */
export const columnsOf = (nameOf: Names): ListColumn<ListedAutomation>[] => [
  { id: "next_run", label: "Starts", text: (a) => sayStarts(a).text, cell: (a) => <TwoLines first={sayStarts(a).text} second={sayStarts(a).more} />, width: 200, order: "time" },
  { id: "last_run", label: "Last run", text: (a) => sayLast(a).text, cell: (a) => { const { text, more, tone } = sayLast(a); return <TwoLines first={text} second={more} tone={tone} quiet={lookedAt(a)} />; }, width: 190, order: "time" },
  { id: "owner", label: "Owner", text: (a) => (a.owner ? nameOf(a.owner) : "No owner"), width: 120, order: "text" },
  { id: "updated", label: "Changed", text: (a) => sayWhen(new Date(a.updated_at)), cell: (a) => <When at={a.updated_at} />, width: 104, order: "time" },
  { id: "category", label: "Category", text: (a) => a.category || "None", cell: (a) => orNone(a.category), width: 110, order: "text" },
  { id: "projects", label: "Projects", text: (a) => projectsOf(a) || "None", cell: (a) => orNone(projectsOf(a)), width: 150 },
  { id: "tags", label: "Tags", text: (a) => a.tags.join(", ") || "None", cell: (a) => orNone(a.tags.join(", ")), width: 130, hidden: true },
];

export interface RowDoing {
  base: Base;
  nameOf: Names;
  go: Navigate;
  run: (a: ListedAutomation) => void;
  look: (a: ListedAutomation) => void;
  project: (a: ListedAutomation) => void;
  turn: (a: ListedAutomation, on: boolean) => void;
  /** The star of each; none among the administration pages. */
  stars: (id: string) => Pick<ListRow, "starred" | "onStar">;
}

function turning(a: ListedAutomation, d: RowDoing, reason?: string): Action[] {
  if (a.schedules.length === 0 || a.state === "off") return [];
  const paused = a.schedules.every((s) => !s.enabled);
  return [{ id: "turn", label: paused ? "Resume the schedule" : "Pause the schedule", icon: paused ? Play : Pause, reason, onSelect: () => d.turn(a, paused) }];
}

function failing(a: ListedAutomation, d: RowDoing, reason?: string): Action[] {
  const failed = a.failed_run_id;
  if (!failed) return [];
  return [
    { id: "failed", label: "Open the failed run", icon: CircleX, onSelect: () => d.go(toRun(a.id, failed, d.base)) },
    { id: "look", label: lookedAt(a) ? "Change the note…" : "Mark as looked at…", icon: Eye, reason, onSelect: () => d.look(a) },
  ];
}

function runActions(a: ListedAutomation, d: RowDoing): Action[] {
  if (a.library) return [];
  const reason = a.can_change ? undefined : OWNERS_ONLY;
  return [{ id: "run", label: "Run now…", icon: Play, reason, onSelect: () => d.run(a) }, ...turning(a, d, reason), ...failing(a, d, reason)];
}

/** The row of a phone: how it stands comes first. */
function lineOf(a: ListedAutomation, d: RowDoing): ListRow["line"] {
  const [starts, last, mark] = [sayStarts(a), sayLast(a), markOf(a)];
  const loud = last.tone === "bad" && !lookedAt(a);
  return [
    mark,
    <span key="last" className={loud ? "text-destructive" : undefined}>{last.tone && <StatusMark tone={last.tone} className="mr-1.5" />}{last.text}</span>,
    starts.text,
    !mark && starts.more,
    a.owner ? d.nameOf(a.owner) : "No owner",
  ].filter((part) => part !== undefined && part !== false && part !== "");
}

export function rowOf(a: ListedAutomation, d: RowDoing): ListRow {
  const to = toAutomation(a.id, undefined, d.base);
  return {
    id: a.id,
    name: titleOf(a),
    href: linkTo(to),
    onOpen: () => d.go(to),
    ...d.stars(a.id),
    under: [markOf(a), a.behind.length > 0 && "Uses an older library"].filter(Boolean).join(" · ") || undefined,
    line: lineOf(a, d),
    only: a.owner ? [{ filter: "owner", value: a.owner, label: "Only automations of this person", icon: User }] : [],
    actions: [runActions(a, d), [{ id: "project", label: "Add to a project…", icon: FolderPlus, onSelect: () => d.project(a) }]],
  };
}
