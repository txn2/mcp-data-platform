import { AtSign, Bell, Box, Database, FileOutput, Globe, LayoutGrid, Library, Table2, Webhook, Zap, type LucideIcon } from "lucide-react";

import type { AppDiagram, AppLink, AppNode, Differs, LinkKind, NodeKind } from "@/api/applications/parts";
import type { Part } from "@/api/applications/types";
import { compareOrdinal } from "@/lib/sortByName";
import { plural } from "@/lib/values";
import { saySchedule } from "@/pages/automations/words";
import { sentence } from "../words";

// The parts of an application and what links them, in the direction in which
// the work and the data go: a table comes before the automation that reads it.

const KIND: Record<NodeKind, { word: string; icon: LucideIcon }> = {
  source: { word: "Webhook source", icon: Webhook },
  site: { word: "Site", icon: Globe },
  endpoint: { word: "Endpoint", icon: AtSign },
  script: { word: "Automation", icon: Zap },
  library: { word: "Library", icon: Library },
  asset: { word: "Asset", icon: LayoutGrid },
  schema: { word: "Database schema", icon: Database },
  table: { word: "Table", icon: Table2 },
  channel: { word: "Channel", icon: Bell },
  output: { word: "File", icon: FileOutput },
};
/** A server that is newer than this page can know a kind that is not above. It is drawn all the same. */
const kindOf = (kind: NodeKind) => KIND[kind] ?? { word: sentence(kind.replace(/_/g, " ")).replace(/\.$/, ""), icon: Box };

export type ChangeMark = "New" | "Changed" | "Removed";
const MARK: Record<Differs, ChangeMark | undefined> = { added: "New", changed: "Changed", removed: "Removed", unchanged: undefined };

export interface Item {
  id: string;
  kind: NodeKind;
  /** "Table" */
  word: string;
  icon: LucideIcon;
  name: string;
  /** What starts an automation. Of anything else its kind, and where it is. */
  under: string;
  does?: string;
  problem?: { word: string; text: string };
  mark?: ChangeMark;
  /** "Version 4 to 5" */
  versions?: string;
  /** Tables and files that are drawn on this automation, in a large application. */
  own: Item[];
  /** Named where the lines from this automation come from a table that is drawn on it: "Writes orders". */
  writes?: string;
  /** Automations that start and do the same, drawn as one. */
  members: Item[];
}

/** What each end of a link calls it. */
interface Ends {
  from: string;
  to: string;
  /** The data goes the other way than the server's link, which begins at the one that acts. */
  back?: boolean;
}

const ENDS: Record<LinkKind, Ends> = {
  event: { from: "Starts", to: "Events from" },
  reads: { from: "Reads", to: "Read by", back: true },
  writes: { from: "Writes", to: "Filled by" },
  loads: { from: "Uses", to: "Used by", back: true },
  exports: { from: "Writes", to: "Written by" },
  refreshes: { from: "Writes", to: "Updated by" },
  notifies: { from: "Sends to", to: "Messages from" },
  posts: { from: "Sends to", to: "Messages from" },
  calls: { from: "Calls", to: "Called by", back: true },
  embeds: { from: "Shows", to: "Shown in", back: true },
  submits: { from: "Sends to", to: "Receives from" },
};

export interface Wire {
  from: string;
  to: string;
  /** It is read and written: the arrow has two ends. */
  both: boolean;
  removed: boolean;
}

/** One link of the server, from the item that acts. */
export interface Relation {
  from: string;
  to: string;
  kind: LinkKind;
}

export interface AppFlow {
  items: Item[];
  wires: Wire[];
  relations: Relation[];
}

const PROBLEM: Record<string, string> = { unwritten_table: "No source", library_version: "Uses another version of a library", foreign_schema: "Uses a table of another schema" };
const SCHEDULE = /^schedule (\S+ \S+ \S+ \S+ \S+) (\S+)$/;

/** What starts an automation, from what the server says about it and from its links. */
function sayStart(n: AppNode, links: AppLink[]): string {
  const lines = n.detail ?? [];
  const schedules = lines.flatMap((text) => {
    const [, cron_spec, timezone] = SCHEDULE.exec(text) ?? [];
    return cron_spec && timezone ? [saySchedule({ cron_spec, timezone })] : [];
  });
  const starts = [
    ...schedules,
    ...(links.some((l) => l.kind === "event" && l.to === n.id) ? ["When an event arrives"] : []),
    ...(lines.some((l) => l.startsWith("endpoint ")) || links.some((l) => l.kind === "calls" && l.to === n.id) ? ["When its address is called"] : []),
  ];
  const [first, ...more] = starts;
  if (!first) return "Manually";
  return more.length ? `${first}, and ${plural(more.length, "other way", "other ways")}` : first;
}

function sayUnder(n: AppNode, links: AppLink[]): string {
  if (n.kind === "script") return sayStart(n, links);
  const { word } = kindOf(n.kind);
  const [where] = n.kind === "table" ? (n.detail ?? []) : [];
  const text = where?.replace(/^connection /, "");
  return text ? `${word} in ${text}` : word;
}

const nameOf = (n: AppNode) => (n.computed ? `${/^[aeiou]/i.test(kindOf(n.kind).word) ? "An" : "A"} ${kindOf(n.kind).word.toLowerCase()} chosen when it runs` : n.label);

function wiresOf(links: AppLink[]): Wire[] {
  const wires = new Map<string, Wire>();
  for (const l of links) {
    const { back } = ENDS[l.kind] ?? { back: false };
    const [from, to] = back ? [l.to, l.from] : [l.from, l.to];
    const other = wires.get(`${to}\n${from}`);
    if (other) Object.assign(other, { both: true, ...(back && { from, to }) });
    else if (from !== to && !wires.has(`${from}\n${to}`)) wires.set(`${from}\n${to}`, { from, to, both: false, removed: l.change === "removed" });
  }
  return [...wires.values()];
}

/** Everything in the application, with nothing put together. */
export function flowOf(d: AppDiagram, parts: Pick<Part, "id" | "description">[]): AppFlow {
  const problems = new Map((d.findings ?? []).filter((f) => f.node).map((f) => [f.node!, f]));
  const linked = new Set(d.links.flatMap((l) => [l.from, l.to]));
  const tables = d.nodes.some((n) => n.kind === "table");
  const items = d.nodes
    // The schema holds its tables, so it is drawn only where it has none.
    .filter((n) => n.kind !== "schema" || !tables || linked.has(n.id) || problems.has(n.id))
    .map((n): Item => {
      const problem = problems.get(n.id);
      const { word, icon } = kindOf(n.kind);
      return {
        id: n.id, kind: n.kind, word, icon, name: nameOf(n), under: sayUnder(n, d.links), own: [], members: [],
        does: parts.find((p) => p.id === n.part_id)?.description || undefined,
        ...(problem && { problem: { word: PROBLEM[problem.kind] ?? "Has a problem", text: sentence(problem.message) } }),
        ...(n.change && { mark: MARK[n.change] }),
        ...(n.change === "changed" && n.was_version && n.version && { versions: `Version ${n.was_version} to ${n.version}` }),
      };
    });
  const there = new Set(items.map((i) => i.id));
  const links = d.links.filter((l) => there.has(l.from) && there.has(l.to));
  return { items, wires: wiresOf(links), relations: links.map(({ from, to, kind }) => ({ from, to, kind })) };
}

/** With more items than this, what belongs to one automation is drawn on it. */
export const MANY = 30;
const ALIKE = 3;
const FOLDS = new Set<NodeKind>(["table", "output"]);

/** Puts tables and files that one automation uses on that automation. */
function onOwner({ items, wires, ...rest }: AppFlow): AppFlow {
  const owns = new Map<string, Item[]>();
  const gone = new Set<string>();
  for (const item of items.filter((i) => FOLDS.has(i.kind) && !i.problem && !i.mark)) {
    const own = wires.filter((w) => w.from === item.id || w.to === item.id);
    const owner = own.length === 1 && items.find((i) => i.id === (own[0]!.from === item.id ? own[0]!.to : own[0]!.from));
    if (!owner || owner.kind !== "script") continue;
    owns.set(owner.id, [...(owns.get(owner.id) ?? []), item]);
    gone.add(item.id);
  }
  return { ...rest, items: items.filter((i) => !gone.has(i.id)).map((i) => ({ ...i, own: owns.get(i.id) ?? [] })), wires: wires.filter((w) => !gone.has(w.from) && !gone.has(w.to)) };
}

/** Draws automations that start at the same time and use the same things as one. */
function alike({ items, wires, ...rest }: AppFlow): AppFlow {
  const key = (i: Item) => [i.under, ...wires.flatMap((w) => (w.from === i.id ? [`>${w.to}${w.both}`] : w.to === i.id ? [`<${w.from}${w.both}`] : [])).sort(compareOrdinal)].join("\n");
  const groups = new Map<string, Item[]>();
  for (const i of items.filter((x) => x.kind === "script" && !x.problem && !x.mark)) groups.set(key(i), [...(groups.get(key(i)) ?? []), i]);
  const as = new Map<string, string>();
  const made = new Map<string, Item>();
  for (const members of [...groups.values()].filter((g) => g.length >= ALIKE)) {
    const [first] = members;
    const id = `group:${first!.id}`;
    members.forEach((m) => as.set(m.id, id));
    made.set(first!.id, { ...first!, id, name: `${first!.name} and ${members.length - 1} more`, does: undefined, members, own: members.flatMap((m) => m.own) });
  }
  const to = (id: string) => as.get(id) ?? id;
  const one = new Map(wires.map((w) => ({ ...w, from: to(w.from), to: to(w.to) })).map((w) => [`${w.from}\n${w.to}`, w]));
  return { ...rest, items: items.flatMap((i) => (as.has(i.id) ? made.get(i.id) ?? [] : [i])), wires: [...one.values()] };
}

/** Draws each table that one automation fills on that automation, so that the drawing has fewer columns. */
function onWriter({ items, wires, ...rest }: AppFlow): AppFlow {
  const as = new Map<string, string>();
  for (const { id } of items.filter((i) => FOLDS.has(i.kind) && !i.problem && !i.mark)) {
    const writers = wires.flatMap((w) => (w.to === id ? [w.from] : w.both && w.from === id ? [w.to] : []));
    if (writers.length === 1 && items.some((i) => i.id === writers[0] && i.kind === "script")) as.set(id, writers[0]!);
  }
  const to = (id: string) => as.get(id) ?? id;
  const moved = wires.map((w) => ({ ...w, from: to(w.from), to: to(w.to), both: w.both && !as.has(w.from) && !as.has(w.to) })).filter((w) => w.from !== w.to);
  const withOwn = (i: Item): Item => {
    const own = items.filter((o) => as.get(o.id) === i.id);
    return own.length ? { ...i, own: [...i.own, ...own], writes: `Writes ${own.map((o) => o.name).join(", ")}` } : i;
  };
  const kept: Wire[] = [];
  for (const w of moved) {
    const back = kept.find((k) => k.from === w.to && k.to === w.from);
    if (back) back.both = true;
    else if (!kept.some((k) => k.from === w.from && k.to === w.to)) kept.push(w);
  }
  return { ...rest, items: items.filter((i) => !as.has(i.id)).map(withOwn), wires: kept };
}

/** A large application with less in it: every item can still be asked for. `fits` tells whether the width is enough. */
export function condensed(flow: AppFlow, fits: (flow: AppFlow) => boolean): AppFlow {
  if (flow.items.length <= MANY) return flow;
  const fewer = alike(onOwner(flow));
  return fits(fewer) ? fewer : onWriter(fewer);
}

/** The item that stands for `id` in a drawing: itself, its group, or the automation it is drawn on. */
export const standsFor = ({ items }: AppFlow, id: string | undefined): string | undefined =>
  id && items.find((i) => i.id === id || i.members.some((m) => m.id === id) || i.own.some((o) => o.id === id))?.id;

export interface Related {
  title: string;
  items: Item[];
}

const ORDER = ["Events from", "Called by", "Receives from", "Reads", "Uses", "Filled by", "Written by", "Updated by", "Messages from", "Shows", "Calls", "Writes", "Sends to", "Starts", "Read by", "Used by", "Shown in"];

/** What an item is linked to, by how: "Reads", "Filled by". */
export function relatedTo({ relations, items }: AppFlow, ids: string[]): Related[] {
  const by = new Map<string, Map<string, Item>>();
  const add = (title: string, id: string) => {
    const item = items.find((i) => i.id === id);
    if (item) by.set(title, (by.get(title) ?? new Map<string, Item>()).set(id, item));
  };
  for (const { from, to, kind } of relations) {
    const ends = ENDS[kind] ?? { from: "Uses", to: "Used by" };
    if (ids.includes(from)) add(ends.from, to);
    if (ids.includes(to)) add(ends.to, from);
  }
  return [...by].sort(([a], [b]) => ORDER.indexOf(a) - ORDER.indexOf(b)).map(([title, found]) => ({ title, items: [...found.values()] }));
}

/** "3 items are different from release 14: 1 new, 2 changed." */
export function sayDifferent({ nodes, compared_with }: AppDiagram): string {
  const count = (c: Differs) => nodes.filter((n) => n.change === c).length;
  const [added, changed, removed] = [count("added"), count("changed"), count("removed")];
  const all = added + changed + removed;
  if (all === 0) return `Nothing changed since release ${compared_with}.`;
  const each = [[added, "new"], [changed, "changed"], [removed, "removed"]].filter(([n]) => n).map(([n, word]) => `${n} ${word}`).join(", ");
  return `${plural(all, "item")} ${all === 1 ? "is" : "are"} different from release ${compared_with}: ${each}.`;
}

const idOf = ({ id, part_id }: AppNode) => part_id ?? id.slice(id.indexOf(":") + 1);

/** Where one item opens, or "". */
export function nodePath(id: string, d: AppDiagram | undefined, admin: boolean): string {
  const n = d?.nodes.find((x) => x.id === id && x.change !== "removed" && !x.computed);
  if (!n) return "";
  const own = encodeURIComponent(idOf(n));
  switch (n.kind) {
    case "script": return `/automations/${own}`;
    case "asset": return `/assets/${own}`;
    case "site": return `/sites/${encodeURIComponent(n.label)}`;
    case "source": return admin ? `/admin/webhooks/${own}` : "";
    default: return "";
  }
}
