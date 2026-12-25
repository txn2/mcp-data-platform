import type { WorkItem } from "@/api/portal/hooks/work";
import { compareNames } from "@/lib/sortByName";
import { byDay, dayFromNow, today } from "../workWords";

// How the page My work narrows and groups what the reader has to do (#3329).

export type GroupBy = "day" | "state" | "project";
export interface MineLook {
  q: string;
  late: boolean;
  blocked: boolean;
  projects: string[];
  group: GroupBy;
}

export const GROUPS: { value: GroupBy; label: string }[] = [{ value: "day", label: "By day" }, { value: "state", label: "By state" }, { value: "project", label: "By project" }];

export function readMine(location: string): MineLook {
  const q = new URLSearchParams(location.split("#")[0]!.split("?")[1] ?? "");
  return { q: q.get("q") ?? "", late: q.has("late"), blocked: q.has("blocked"), projects: q.getAll("project"), group: GROUPS.find((g) => g.value === q.get("group"))?.value ?? "day" };
}

export function mineAddress(look: MineLook): string {
  const q = new URLSearchParams();
  if (look.q) q.set("q", look.q);
  if (look.late) q.set("late", "1");
  if (look.blocked) q.set("blocked", "1");
  for (const p of look.projects) q.append("project", p);
  if (look.group !== "day") q.set("group", look.group);
  const text = q.toString();
  return `/my-work${text ? `?${text}` : ""}`;
}

export const isNarrowed = (l: MineLook) => l.q.trim() !== "" || l.late || l.blocked || l.projects.length > 0;
export const isPressing = (x: WorkItem) => x.late || x.due === today();

const words = (text: string) => text.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

export function fitsMine(l: MineLook) {
  const q = words(l.q.trim());
  return (x: WorkItem) =>
    (q === "" || words(`${x.title} ${x.reference} ${x.project_name} ${x.epic_title}`).includes(q)) &&
    (l.projects.length === 0 || l.projects.includes(x.project)) &&
    (!l.late || isPressing(x)) &&
    (!l.blocked || x.state === "blocked");
}

export interface MineGroup {
  id: string;
  title: string;
  items: WorkItem[];
}

const DAYS: [string, string][] = [["late", "Late"], ["today", "Today"], ["week", "In the next 7 days"], ["later", "Later"], ["none", "Without a day"]];
const STATES: [string, string][] = [["blocked", "Blocked"], ["todo", "To Do"], ["backlog", "Backlog"]];

function dayGroup(x: WorkItem): string {
  if (x.late) return "late";
  if (!x.due) return "none";
  if (x.due === today()) return "today";
  return x.due <= dayFromNow(6) ? "week" : "later";
}

export function groupMine(items: WorkItem[], by: GroupBy): MineGroup[] {
  const key = { day: dayGroup, state: (x: WorkItem) => x.state, project: (x: WorkItem) => x.project }[by];
  const projects = [...new Map(items.map((x) => [x.project, x.project_name]))].sort((a, b) => compareNames(a[1], b[1]));
  const names = { day: DAYS, state: STATES, project: projects }[by];
  const sorted = [...items].sort(byDay);
  return names.map(([id, title]) => ({ id, title, items: sorted.filter((x) => key(x) === id) })).filter((g) => g.items.length > 0);
}
