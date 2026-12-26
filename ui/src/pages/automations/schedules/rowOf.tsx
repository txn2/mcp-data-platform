import { ArrowUpRight, Pause, Pencil, Play, Trash2, User } from "lucide-react";

import type { useSchedules } from "@/api/automations/schedules";
import type { Schedule, ScheduleState } from "@/api/automations/types";
import type { Action } from "@/components/ui/action-menu";
import type { ListColumn, ListFilter, ListRow } from "@/components/ui/list";
import type { Here } from "@/lib/scheduleWords";
import { noProject } from "../list/show";
import { Quiet, TwoLines } from "../parts/cells";
import { linkTo, toAutomation } from "../routes";
import { OWNERS_ONLY, saySchedule, titleOf } from "../words";
import { canSwitch, type ScheduleDoing } from "./ScheduleDetail";
import { HOW_OFTEN, sayNext, STATE } from "./scheduleText";

const RAN = "This schedule has already run. You can pause it instead.";
const orNone = (text: string) => (text ? text : <Quiet>None</Quiet>);
const projectsOf = (s: Schedule) => s.automation.projects.map((p) => p.name).join(", ");

/** What each column says. A column is called what the server sorts by. */
export const columnsOf = (nameOf: (email: string) => string, here: Here): ListColumn<Schedule>[] => [
  { id: "schedule", label: "Schedule", text: saySchedule, width: 220 },
  { id: "next_run", label: "Next run", text: (s) => sayNext(s, here).text, cell: (s) => <TwoLines first={sayNext(s, here).text} second={s.reason} tone={sayNext(s, here).tone} />, width: 190, order: "time" },
  { id: "owner", label: "Owner", text: (s) => (s.automation.owner ? nameOf(s.automation.owner) : "Nobody"), width: 120, order: "text" },
  { id: "category", label: "Category", text: (s) => s.automation.category || "None", cell: (s) => orNone(s.automation.category), width: 110, order: "text" },
  { id: "projects", label: "Projects", text: (s) => projectsOf(s) || "None", cell: (s) => orNone(projectsOf(s)), width: 150 },
  { id: "tags", label: "Tags", text: (s) => s.automation.tags.join(", ") || "None", cell: (s) => orNone(s.automation.tags.join(", ")), width: 130, hidden: true },
];

export interface RowDoing extends ScheduleDoing {
  remove: (s: Schedule) => void;
}

function actionsOf(s: Schedule, d: RowDoing): Action[][] {
  const reason = s.can_change ? undefined : OWNERS_ONLY;
  const paused = s.state === "paused";
  return [
    [{ id: "open", label: "Open the automation", icon: ArrowUpRight, onSelect: () => d.go(toAutomation(s.automation.id, undefined, d.base)) }],
    [
      ...(d.writes ? [{ id: "change", label: "Change the schedule…", icon: Pencil, reason, onSelect: () => d.change(s) }] : []),
      ...(canSwitch(s) ? [{ id: "turn", label: paused ? "Resume" : "Pause", icon: paused ? Play : Pause, reason, onSelect: () => d.turn(s, paused) }] : []),
    ],
  ];
}

export function rowOf(s: Schedule, d: RowDoing, here: Here): ListRow {
  const to = toAutomation(s.automation.id, undefined, d.base);
  const next = sayNext(s, here);
  return {
    id: s.id,
    name: titleOf(s.automation),
    href: linkTo(to),
    onOpen: () => d.go(to),
    line: [saySchedule(s), next.text, s.automation.owner ? d.nameOf(s.automation.owner) : "Nobody owns it"],
    only: s.automation.owner ? [{ filter: "owner", value: s.automation.owner, label: "Only schedules of this person", icon: User }] : [],
    actions: actionsOf(s, d),
    destructive: [{ id: "remove", label: "Remove the schedule…", icon: Trash2, reason: s.can_change ? (s.has_run ? RAN : undefined) : OWNERS_ONLY, onSelect: () => d.remove(s) }],
  };
}

export function filtersOf({ choices }: Pick<ReturnType<typeof useSchedules>, "choices">): ListFilter[] {
  return [
    { id: "owner", label: "Owner", options: choices("owner") },
    { id: "project", label: "Project", options: choices("project", noProject) },
    { id: "state", label: "Status", options: choices("state", (v) => STATE[v as ScheduleState]).filter((o) => o.count !== 0) },
    { id: "how_often", label: "How often", options: choices("how_often", (v) => HOW_OFTEN[v]) },
    { id: "category", label: "Category", options: choices("category") },
    { id: "tag", label: "Tag", options: choices("tag") },
  ];
}
