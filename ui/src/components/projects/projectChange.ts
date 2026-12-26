import type { ProjectSummary } from "@/api/portal/hooks/projects";
import type { TreeChoice } from "@/lib/pickerTree";
import { byName } from "@/lib/sortByName";
import { plural } from "@/lib/values";

// What Add to project (#3296) works out before and after it saves: which
// projects are changed, and what the button and the message say about it.

/** More than this at once would take long, and is more often a slip. */
export const MAX_ADDED = 20;
export const MAX_PROJECT_NAME = 120;

/** One project the items go into, or come out of. */
export interface Change {
  id: string;
  on: boolean;
}

/** The changes asked for, those that add first. `now` is where every item already is. */
export function changesOf(asked: ReadonlyMap<string, boolean>, now: ReadonlySet<string>): Change[] {
  const all = [...asked].filter(([id, on]) => on !== now.has(id)).map(([id, on]) => ({ id, on }));
  return [...all.filter((c) => c.on), ...all.filter((c) => !c.on)];
}

const counts = (changes: Change[]) => {
  const added = changes.filter((c) => c.on).length;
  return { added, taken: changes.length - added };
};

/** What the button does: "Add", "Add to 3 projects", "Add to 1, take out of 2". */
export function sayChanges(changes: Change[]): string {
  const { added, taken } = counts(changes);
  if (added && taken) return `Add to ${added}, remove from ${taken}`;
  if (taken) return `Remove from ${plural(taken, "project")}`;
  return added > 1 ? `Add to ${added} projects` : "Add";
}

/** What was done, naming the project when there is one. */
export function sayChanged(changes: Change[], nameOf: (id: string) => string): string {
  const { added, taken } = counts(changes);
  const to = (on: boolean, n: number) => (n === 1 ? nameOf(changes.find((c) => c.on === on)!.id) : `${n} projects`);
  return [added && `Added to ${to(true, added)}`, taken && `${added ? "removed" : "Removed"} from ${to(false, taken)}`].filter(Boolean).join(", ");
}

/** Why no more can be added, or "". */
export function tooManyProjects(changes: Change[]): string {
  const over = counts(changes).added - MAX_ADDED;
  return over > 0 ? `You can add to ${MAX_ADDED} projects at a time. Clear ${over} to continue.` : "";
}

/** The projects as the tree shows them. One whose parent the reader is not on stands at the top. */
export function choicesOf(projects: ProjectSummary[]): TreeChoice[] {
  const ids = new Set(projects.map((p) => p.id));
  return [...projects].sort(byName((p) => p.name)).map((p) => ({ id: p.id, title: p.name, in: p.parent_id && ids.has(p.parent_id) ? p.parent_id : "" }));
}

/** Whether a project of that name stands there already. */
export const nameTaken = (choices: TreeChoice[], name: string, where: string) =>
  choices.some((c) => c.in === where && c.title.trim().toLowerCase() === name.trim().toLowerCase());

const RECENT = "portal-projects-added-to";
const REMEMBERED = 3;

/** The projects this browser last added something to, the newest first. */
export function recentProjects(): string[] {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(RECENT) ?? "[]");
    return Array.isArray(kept) ? kept.filter((id): id is string => typeof id === "string").slice(0, REMEMBERED) : [];
  } catch {
    return [];
  }
}

export function rememberProjects(ids: string[]): void {
  if (ids.length === 0) return;
  try {
    localStorage.setItem(RECENT, JSON.stringify([...new Set([...ids, ...recentProjects()])].slice(0, REMEMBERED)));
  } catch {
    // Without storage the list only has no recent ones.
  }
}
