import type { PromptRequest, PromptRow } from "@/api/prompts/types";
import { plural } from "@/lib/values";
import { sayFor, STATUS } from "../parts/words";

// What the prompts of everyone are called on the pages for administrators (#3451).

type PersonaOf = (name: string) => string;

const and = (names: string[]) => (names.length < 2 ? names.join("") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`);

/** "the persona Store manager", "the personas Analyst and Store manager" */
export const personasOf = (names: string[], personaOf: PersonaOf) => `the persona${names.length === 1 ? "" : "s"} ${and(names.map(personaOf))}`;

/** Who can use it. */
export function sayPeople(p: PromptRow, personaOf: PersonaOf): string {
  if (p.scope !== "personal") return sayFor(p, personaOf);
  const shared = p.shared_with?.length ?? 0;
  return shared > 0 ? `The owner and ${plural(shared, "person", "people")}` : "Only the owner";
}

/** What a request asks for, in one line of the list. */
export function sayRequest(r: PromptRequest, personaOf: PersonaOf): string {
  if (r.kind === "text") return "New text";
  return `Make available to ${r.kind === "everyone" ? "everyone" : and((r.personas ?? []).map(personaOf))}`;
}

/** What stands under the status. */
export function sayMore(p: PromptRow): string {
  if (!p.enabled) return "Turned off";
  if (!p.request) return "";
  return p.request.kind === "text" ? "New text to review" : "Open request";
}

export const sayStanding = (p: PromptRow) => [STATUS[p.status], sayMore(p).toLowerCase()].filter(Boolean).join(", ");

/** Why nobody can run it, although it was given to people. */
export function sayStopped(p: PromptRow): string {
  if (!p.enabled) return "The prompt is turned off. It cannot be run until you turn it on.";
  if (p.status === "deprecated") return "It is still marked as outdated, so it is not in the library.";
  return p.status === "superseded" ? "It is still marked as replaced, so it is not in the library." : "";
}

/** What happens when a request is approved. */
export function sayAfter(p: PromptRow, r: PromptRequest, personaOf: PersonaOf): string {
  const stopped = sayStopped(p);
  const who = (all: boolean, names: string[], one: string, many: string) => (all ? `Everyone ${one}` : `People with ${personasOf(names, personaOf)} ${many}`);
  if (r.kind === "text") return stopped ? `The new text is used after approval. ${stopped}` : `${who(p.scope !== "persona", p.personas, "gets", "get")} the new text immediately.`;
  if (stopped) return `It is added to the library for ${r.kind === "everyone" ? "everyone" : `people with ${personasOf(r.personas ?? [], personaOf)}`}. ${stopped}`;
  return `${who(r.kind === "everyone", r.personas ?? [], "can", "can")} run it from the library.`;
}
