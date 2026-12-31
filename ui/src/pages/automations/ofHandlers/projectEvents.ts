import type { OfHandler } from "@/api/automations/of";
import { STATES } from "@/pages/projects/work/workWords";
import { quoted } from "../words";

// What can happen in a project and start an automation (#3740).

export const PROJECT_EVENTS = [
  { value: "created", label: "A work item or epic is created", short: "new work item" },
  { value: "state", label: "Its state changes", short: "changed state" },
  { value: "assigned", label: "It is assigned", short: "new assignee" },
  { value: "due", label: "Its date changes", short: "changed date" },
  { value: "late", label: "It becomes late", short: "late work item" },
  { value: "moved", label: "It moves to another epic", short: "moved work item" },
  { value: "archived", label: "It is archived or restored", short: "archived or restored work item" },
  { value: "attribute", label: "An attribute changes", short: "changed attribute" },
  { value: "entry", label: "A logbook entry is added, changed or deleted", short: "logbook entry" },
  { value: "budget", label: "A budget or goal reaches a percentage", short: "budget or goal reached" },
  { value: "comment", label: "A comment is added", short: "new comment" },
  { value: "member", label: "Someone joins or leaves the team", short: "team change" },
  { value: "linked", label: "Something is linked to it", short: "new link" },
];

/** What a condition can be about. Those without values are typed. */
export const CONDITIONS: { value: string; label: string; values?: string[] }[] = [
  { value: "State", label: "State", values: STATES.map((s) => s.title) },
  { value: "Assignee", label: "Assignee" },
  { value: "Epic", label: "Epic" },
  { value: "Logbook", label: "Logbook" },
  { value: "Priority", label: "Priority", values: ["High", "Medium", "Low"] },
];

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** "Changed state, late work item or new comment" */
export function sayEvents(events: string[] = []): string {
  const said = PROJECT_EVENTS.filter((e) => events.includes(e.value)).map((e) => e.short);
  return capital(said.length > 1 ? `${said.slice(0, -1).join(", ")} or ${said[said.length - 1]}` : (said[0] ?? "nothing"));
}

export const sayOnlyWhen = (h: Pick<OfHandler, "only_when">) => (h.only_when ?? []).map((c) => `${c.what} is ${c.is}`).join(" and ");

export const sayProject = (h: OfHandler) => `${sayEvents(h.events)} in ${h.project ? quoted(h.project_name || h.project, 80) : "any project"}`;
