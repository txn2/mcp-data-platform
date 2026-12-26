import type { PersonaFor, PersonaRow } from "@/api/admin/hooks/personaPages";
import type { PersonaReferences } from "@/api/admin/types";
import { Gap } from "@/components/ui/values";
import { andMore, firstOf } from "@/lib/peopleWords";
import { plural, sayCount } from "@/lib/values";

export const LIST = "/admin/personas";
export const SETTINGS = "/admin/settings/personas";

export const FOR: Record<PersonaFor, { label: string; help: string }> = {
  internal: { label: "Internal people", help: "People of this organization." },
  external: { label: "External people", help: "People outside your organization. They see only items shared with them." },
  program: { label: "Program", help: "Another system that signs in with an API key." },
};
export const FORS = Object.keys(FOR) as PersonaFor[];

export const SET_IN: Record<PersonaRow["set_in"], string> = { portal: "Portal", file: "Configuration file", both: "Portal, overrides the configuration file" };

/** "All 14", "9 of 14" or "None" */
export const ofN = (n: number, all: number) => {
  if (n === 0) return "None";
  return n === all ? `All ${sayCount(all)}` : `${sayCount(n)} of ${sayCount(all)}`;
};
export const OfN = ({ n, all }: { n: number; all: number }) => (n === 0 ? <Gap kind="none" /> : ofN(n, all));

/** Who has it: "24 people", "2 API keys" or "No people". */
export function hasIt(p: PersonaRow): string {
  const people = p.people > 0 ? plural(p.people, "person", "people") : "";
  if (p.for === "program") return [plural(p.api_keys, "API key"), people].filter(Boolean).join(", ");
  return people || "No people";
}

/** "for 24 people", or "for up to 24 people" where some of them have another persona too. */
export function forPeople({ people, only }: Pick<PersonaRow, "people" | "only">, /** The first of them. */ names: string[] = []): string {
  if (people === 0) return "";
  const who = names.length > 0 && andMore(names, people);
  if (only < people) return `for up to ${plural(people, "person", "people")}${who ? `: ${who}` : ""}`;
  return `for ${who || plural(people, "person", "people")}`;
}

export const LOSE = "can no longer open the portal, and their assistants lose access";

export interface ReferenceLine {
  id: string;
  text: string;
  /** Which ones, where the server names them. */
  names: string;
  /** Where they are. */
  to?: string;
  /** What they are called there. */
  place?: string;
  /** It carries the roles of the persona, so it loses its access with it. */
  byRole?: boolean;
}

/** What else names a persona, each with its number. */
export function referencesOf(r: PersonaReferences): ReferenceLine[] {
  const { named } = r.secrets;
  const lines: (ReferenceLine & { n: number })[] = [
    { id: "secrets", n: named.length, text: `${plural(named.length, "secret")} it can use`, names: firstOf(named), to: "/admin/secrets", place: "Secrets" },
    { id: "grants", n: r.script_grants, text: `${plural(r.script_grants, "automation")} that people with this persona can run`, names: "", to: "/admin/automations", place: "Automations" },
    { id: "versions", n: r.script_versions, text: `${plural(r.script_versions, "automation")} that ${r.script_versions === 1 ? "runs" : "run"} with its permissions`, names: "", to: "/admin/automations", place: "Automations", byRole: true },
    { id: "prompts", n: r.prompts, text: `${plural(r.prompts, "prompt")} limited to this persona`, names: "", to: "/admin/prompts", place: "Prompts" },
    { id: "shares", n: r.shares, text: `${plural(r.shares, "item")} shared with it`, names: "" },
    { id: "webhooks", n: r.webhook_sources.length, text: `${plural(r.webhook_sources.length, "webhook")} that ${r.webhook_sources.length === 1 ? "writes" : "write"} to its folder`, names: firstOf(r.webhook_sources), to: "/admin/webhooks", place: "Webhooks" },
    { id: "endpoints", n: r.endpoints.length, text: `${plural(r.endpoints.length, "endpoint")} that people with this persona can call`, names: firstOf(r.endpoints), to: "/admin/automations/endpoints", place: "Endpoints" },
    { id: "keys", n: r.api_keys, text: `${plural(r.api_keys, "API key")} with its permissions`, names: "", to: "/admin/keys", place: "Keys", byRole: true },
  ];
  return lines.filter((l) => l.n > 0);
}

/** A short name made from the shown one. */
export const shortNameOf = (name: string) =>
  name.normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase().replace(/[^a-z0-9]+/g, "-").slice(0, 60).replace(/^-+|-+$/g, "");
