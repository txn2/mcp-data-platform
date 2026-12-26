import type { FilterChoice, ListFilter } from "@/components/ui/list-filters";
import { FOR_FILTER, NOT_IN_ONE, PORTAL, STATUS_FILTER, USE_FILTER } from "../parts/words";

interface Known {
  choices: (filter: string, name?: (value: string) => string | undefined) => FilterChoice[];
  personaOf: (name: string) => string;
  me?: string;
  /** This server records runs. */
  used: boolean;
  /** Off where every prompt has the same one. */
  status: boolean;
  /** Whose prompts they are comes first where they are everyone's. */
  everyone?: boolean;
}

const FIRST = ["owner", "for", "status", "use", "collection"];

/** The filters of the lists of prompts, those of administrators included. */
export function promptFilters({ choices, personaOf, me, used, status, everyone }: Known): ListFilter[] {
  const mine = me?.toLowerCase();
  const owners = choices("owner", (v) => (v === "portal" ? PORTAL : undefined)).map((o) => (o.value.toLowerCase() === mine ? { ...o, label: `You (${o.label})` } : o));
  const all: ListFilter[] = [
    { id: "collection", label: "Collection", options: choices("collection", (v) => (v === "" ? NOT_IN_ONE : undefined)) },
    ...(status ? [{ id: "status", label: "Status", options: choices("status", (v) => STATUS_FILTER[v]) }] : []),
    { id: "owner", label: "Owner", options: owners },
    { id: "for", label: "Available to", options: choices("for", (v) => FOR_FILTER[v] ?? personaOf(v)) },
    ...(used ? [{ id: "use", label: "Use", options: choices("use", (v) => USE_FILTER[v]) }] : []),
    { id: "project", label: "Project", options: choices("project", (v) => (v === "none" ? "None" : undefined)) },
    { id: "tag", label: "Tag", options: choices("tag") },
  ];
  const placeOf = ({ id }: ListFilter) => (FIRST.includes(id) ? FIRST.indexOf(id) : FIRST.length);
  return everyone ? all.sort((a, b) => placeOf(a) - placeOf(b)) : all;
}
