import type { ToolRow } from "@/api/admin/hooks/tools";
import type { EffectiveAccess, PersonaCreateRequest } from "@/api/admin/types";
import type { PersonaRules } from "@/api/admin/hooks/personaPages";
import { decide, factsOf, hitsOf, isPlain, type Decision, type Rule, type RuleHits, type RuleItem, type RuleKind } from "@/lib/rule";
import { matcher } from "@/lib/rulePattern";
import { plural } from "@/lib/values";
import type { Changed } from "./SaveBar";

// What the rules of a persona let its assistants use (#3481). A tool that works
// through connections needs a rule for itself and an open connection.

export interface Rules {
  tools: Rule[];
  connections: Rule[];
}
export type What = keyof Rules;

const shared = { yes: "Can use", no: "Cannot use", says: () => "", how: "" };
export const KINDS: Record<What, RuleKind> = {
  tools: { ...shared, word: ["tool", "tools"], example: "trino_*", help: "" },
  connections: { ...shared, word: ["connection", "connections"], example: "warehouse*", help: "" },
};

const listOf = (allow: string[] = [], deny: string[] = []): Rule[] => [...allow.map((pattern): Rule => ({ effect: "allow", pattern })), ...deny.map((pattern): Rule => ({ effect: "deny", pattern }))];
const patterns = (rules: Rule[], effect: Rule["effect"]) => rules.filter((r) => r.effect === effect).map((r) => r.pattern);

export const readRules = (p: PersonaCreateRequest): Rules => ({ tools: listOf(p.allow_tools, p.deny_tools), connections: listOf(p.allow_connections, p.deny_connections) });
export const writeRules = ({ tools, connections }: Rules): PersonaRules => ({ allow_tools: patterns(tools, "allow"), deny_tools: patterns(tools, "deny"), allow_connections: patterns(connections, "allow"), deny_connections: patterns(connections, "deny") });

/** A tool or a connection, with what the page says about it. */
export interface Item extends RuleItem {
  title: string;
  about: string;
  /** Its group, and what that is called. */
  kind: string;
  kindName: string;
  /** The connections that a tool works through. Empty where it needs none. */
  through: string[];
  effect?: ToolRow["effect"];
}

const CONNECTION_KINDS: Record<string, string> = { trino: "Trino", s3: "S3", api: "APIs", graphql: "GraphQL", appdb: "Application databases", mcp: "Connected servers" };

type Reported = EffectiveAccess["tools"]["items"][number];

/** Tools of a connected server are grouped by the server, the others by what they work on. */
function groupOf({ kind = "", connections }: Reported, t?: ToolRow): Pick<Item, "kind" | "kindName"> {
  const from = kind === "mcp" ? connections[0]?.name : undefined;
  return from ? { kind: `mcp ${from}`, kindName: `From ${from}` } : { kind, kindName: t?.kind_name || "Other tools" };
}

function toolItems(report: EffectiveAccess, tools: ToolRow[]): Item[] {
  const known = new Map(tools.map((t) => [t.name, t]));
  return report.tools.items.map((r) => {
    const t = known.get(r.name);
    return { id: r.name, title: t?.title || r.name, about: t?.description ?? "", ...groupOf(r, t), through: r.connections.map((c) => c.name), effect: t?.effect };
  });
}

const connectionItems = (report: EffectiveAccess): Item[] =>
  report.connections.items.map((c) => ({
    id: c.name, title: c.name, kind: c.kind, kindName: CONNECTION_KINDS[c.kind] ?? c.kind, through: [],
    about: [c.scratch && "Contains the scratch tables.", c.used_by_channels.length > 0 && `Used by the notification channel ${c.used_by_channels.map((n) => `“${n}”`).join(", ")}.`].filter(Boolean).join(" "),
  }));

export type Items = Record<What, Item[]>;
export const itemsOf = (report: EffectiveAccess, tools: ToolRow[]): Items => ({ tools: toolItems(report, tools), connections: connectionItems(report) });

/** One set of rules laid over everything there is. */
export interface State {
  hits: Record<What, RuleHits[]>;
  decided: (what: What, id: string) => Decision;
  /** The connections of a tool that are open. */
  openFor: (item: Item) => number;
  /** Its people can really use it. */
  usable: (what: What, item: Item) => boolean;
}

export function stateOf(rules: Rules, items: Items): State {
  const hits = { tools: hitsOf(KINDS.tools, rules.tools, items.tools), connections: hitsOf(KINDS.connections, rules.connections, items.connections) };
  const decided = (what: What, id: string) => decide(KINDS[what], hits[what], id);
  const open = new Set(items.connections.filter((c) => decided("connections", c.id).ok).map((c) => c.id));
  const openFor = (item: Item) => item.through.filter((c) => open.has(c)).length;
  return { hits, decided, openFor, usable: (what, item) => decided(what, item.id).ok && (item.through.length === 0 || openFor(item) > 0) };
}

/** What its people can use after a save and could not before, and the other way round. */
export function changesOf(was: State, now: State, items: Items): Changed[] {
  return (["tools", "connections"] as const).flatMap((what) => {
    const word = KINDS[what].word;
    const more = items[what].filter((i) => !was.usable(what, i) && now.usable(what, i));
    const less = items[what].filter((i) => was.usable(what, i) && !now.usable(what, i));
    return [
      { id: `${what} more`, text: `${plural(more.length, ...word)} added`, names: more.map((i) => i.title) },
      { id: `${what} less`, text: `${plural(less.length, ...word)} removed`, names: less.map((i) => i.title) },
    ].filter((c) => c.names.length > 0);
  });
}

/** "trino_*": the start that all names of a group share and no other name has. One rule then covers the group, and what is added to it later. */
export function startOf(group: Item[], all: Item[]): string {
  const [first] = group;
  const at = first ? first.id.indexOf(first.kind.startsWith("mcp ") ? "__" : "_") : -1;
  if (!first || at < 1) return "";
  const pattern = `${first.id.slice(0, first.id.startsWith("__", at) ? at + 2 : at + 1)}*`;
  const fits = matcher(pattern);
  return group.every((i) => fits(i.id)) && !all.some((i) => i.kind !== first.kind && fits(i.id)) ? pattern : "";
}

/** The rules that are more than the choice beside one item, each with what it fits. */
export function patternsOf(what: What, rules: Rule[], state: State, items: Item[]) {
  const names = new Set(items.map((i) => i.id));
  const wide = rules.filter((r) => !isPlain(r.pattern) || !names.has(r.pattern));
  return wide.map((rule) => ({ rule, facts: factsOf(KINDS[what], state.hits[what], state.hits[what].find((h) => h.rule === rule)!, items) }));
}

export interface Hint {
  title: string;
  text: string;
}

const NEEDS_SEARCH: [id: string, hint: Hint][] = [
  ["fetch", { title: "“Open an item” is allowed without Search.", text: "Assistants can open only items they are given." }],
  ["trino_query", { title: "Queries are allowed without Search.", text: "Queries are rejected until the assistant has searched once." }],
  ["memory_capture", { title: "Memories are allowed without Search.", text: "Assistants can save memories but cannot find them again." }],
  ["apply_knowledge", { title: "Changing knowledge is allowed without Search.", text: "Assistants cannot check what already exists." }],
];

function searchHints(can: (id: string) => boolean): Hint[] {
  if (!can("search")) return NEEDS_SEARCH.filter(([id]) => can(id)).map(([, hint]) => hint);
  return can("fetch") ? [] : [{ title: "Search is allowed without “Open an item”.", text: "Assistants can find items but cannot open them." }];
}

function noConnection(dead: Item[]): Hint {
  const names = dead.slice(0, 3).map((t) => t.title).join(", ");
  return { title: `${plural(dead.length, "allowed tool has", "allowed tools have")} no connection.`, text: `${dead.length === 1 ? "It has" : "They have"} no effect: ${names}${dead.length > 3 ? ` and ${dead.length - 3} more` : ""}.` };
}

/** What does not work together, though every rule is fine by itself. */
export function hintsOf(state: State, items: Items): Hint[] {
  const allowed = items.tools.filter((t) => state.decided("tools", t.id).ok);
  if (allowed.length === 0) return [{ title: "No tools are allowed.", text: "Assistants with this persona cannot do anything." }];
  const connected = items.connections.some((c) => state.usable("connections", c));
  const dead = allowed.filter((t) => !state.usable("tools", t));
  const alone = !connected && items.connections.length > 0;
  return [
    ...(alone ? [{ title: "No connections are allowed.", text: "Assistants cannot access any connected system." }] : []),
    ...searchHints((id) => items.tools.some((t) => t.id === id && state.usable("tools", t))),
    ...(connected && dead.length > 0 ? [noConnection(dead)] : []),
  ];
}

export interface Start {
  id: string;
  label: string;
  hint: string;
  rules: (tools: Item[]) => Rule[];
}
const allow = (pattern: string): Rule => ({ effect: "allow", pattern });
const NOT_NEW = ["api_export", "graphql_export"];

/** Ready-made rules for tools. They replace those that are there. */
export const STARTS: Start[] = [
  { id: "all", label: "All tools", hint: "All current and future tools", rules: () => [allow("*")] },
  { id: "read", label: "Read-only", hint: "Search and queries. No tools that add, change, send or delete", rules: (tools) => tools.filter((t) => t.effect === "reads").map((t) => allow(t.id)) },
  { id: "add", label: "Read and create", hint: "Also save assets and exports, add records in connected systems and send messages. No changes to existing items", rules: (tools) => tools.filter((t) => (t.effect === "reads" || t.effect === "adds") && !NOT_NEW.includes(t.id)).map((t) => allow(t.id)) },
  { id: "none", label: "No tools", hint: "Removes all rules for tools", rules: () => [] },
];
