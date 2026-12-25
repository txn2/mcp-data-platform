import type { PromptRow, PromptStatus, PromptValue } from "@/api/prompts/types";
import type { Nouns } from "@/lib/list";
import { plural } from "@/lib/values";

// What the pages of prompts call things.

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

export const PROMPTS: Nouns = ["prompt", "prompts"];
/** The owner of what came with the setup of the portal. */
export const PORTAL = "The portal";
export const NOT_IN_ONE = "In no collection";

/** Where a prompt is opened from: a person's own list, or everyone's for administrators. */
export type Home = "/prompts" | "/admin/prompts";
export const toPrompt = (id: string, home: Home = "/prompts") => `${home}/${encodeURIComponent(id)}`;
export const toEdit = (id: string, home?: Home) => `${toPrompt(id, home)}/edit`;

const SHOWN = 60;
const short = (name: string) => (name.length > SHOWN ? `${name.slice(0, SHOWN - 1)}…` : name);
export const quoted = (name: string) => `“${short(name)}”`;

/** What people call it. */
export const titleOf = (p: { name: string; display_name: string }) => p.display_name || p.name;
/** The name of the one, or how many. */
export const subject = (rows: { name: string; display_name: string }[]) => (rows.length === 1 ? quoted(titleOf(rows[0]!)) : plural(rows.length, ...PROMPTS));

export const STATUS: Record<PromptStatus, string> = { draft: "Draft", approved: "Approved", deprecated: "Outdated", superseded: "Replaced" };
export const STATUS_FILTER: Record<string, string> = { ...STATUS, waiting: "Waiting for review", off: "Turned off" };
export const sayStatus = (p: PromptRow) => [STATUS[p.status], ...(p.request ? ["waiting for review"] : []), ...(p.enabled ? [] : ["turned off"])].join(", ");

export const FOR_FILTER: Record<string, string> = { owner: "Only you", shared: "Shared with you", everyone: "Everyone", people: "People with a persona" };

/** What people call the personas that a prompt names, by the prompt itself where it says so. */
export const titlesIn = ({ persona_titles: titles = {} }: Pick<PromptRow, "persona_titles">, personaOf: (name: string) => string) => (name: string) => titles[name] || personaOf(name);

/** Who gets it. `personaOf` gives a persona the name people know. */
export function sayFor(p: PromptRow, personaOf: (name: string) => string): string {
  if (p.scope === "global") return "Everyone";
  if (p.scope === "persona") return p.personas.map(titlesIn(p, personaOf)).join(", ");
  if (p.shared_by) return "Shared with you";
  return p.mine ? "Only you" : "Only the owner";
}

const DAY = 86_400_000;
const NEW_DAYS = 7;
const OLD_DAYS = 60;
const daysSince = (at: string) => (Date.now() - new Date(at).getTime()) / DAY;

export const isNew = (p: Pick<PromptRow, "created_at">) => daysSince(p.created_at) <= NEW_DAYS;
export const isUnused = (p: PromptRow) => (p.last_run_at ? daysSince(p.last_run_at) > OLD_DAYS : !isNew(p));

export const USE_FILTER: Record<string, string> = { new: "New, not run yet", never: "Never run", old: "Not run in 60 days", recent: "Run in the last 60 days" };

/** The sentence that runs it in a chat. What was not filled in yet stands in angle brackets. */
export function sentenceOf(p: { name: string; arguments: PromptValue[] }, given: Record<string, string> = {}): string {
  const values = p.arguments.filter((a) => a.required || given[a.name]?.trim()).map((a) => `${a.name} ${given[a.name]?.trim() || `<${a.name}>`}`);
  return `Run the ${p.name} prompt${values.length ? ` with ${values.join(", ")}` : ""}`;
}

export const COPIED = "Copied. Paste it into the chat with your assistant.";

/** Why this person cannot move or change it. */
export function whyNotMine(p: PromptRow, what = "moved"): string | undefined {
  if (p.may_change) return undefined;
  if (p.system) return `This prompt belongs to the setup of the portal and cannot be ${what}`;
  return p.library ? `Only an administrator can ${what === "moved" ? "move" : "change"} prompts of the library` : "Only the owner can do this";
}
