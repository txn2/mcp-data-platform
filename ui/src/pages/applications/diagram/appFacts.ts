import { AtSign, Bell, Box, Database, FileOutput, Globe, LayoutGrid, Library, Table2, Webhook, Zap, type LucideIcon } from "lucide-react";

import type { AppDiagram, AppLink, AppNode, Differs, LinkKind, NodeKind } from "@/api/applications/parts";
import type { ChangeMark, DiagramFacts, DiagramNode } from "@/lib/diagram";
import { saySchedule } from "@/pages/automations/words";
import { plural } from "@/lib/values";
import { sentence } from "../words";

// The parts of an application and what they use, for the shared drawing (#3374).

const KIND: Record<NodeKind, { word: string; icon: LucideIcon; column: number }> = {
  source: { word: "Webhook source", icon: Webhook, column: 0 },
  site: { word: "Site", icon: Globe, column: 0 },
  endpoint: { word: "Endpoint", icon: AtSign, column: 0 },
  script: { word: "Automation", icon: Zap, column: 1 },
  library: { word: "Library", icon: Library, column: 2 },
  asset: { word: "Asset", icon: LayoutGrid, column: 2 },
  schema: { word: "Database schema", icon: Database, column: 2 },
  table: { word: "Table", icon: Table2, column: 2 },
  channel: { word: "Notification channel", icon: Bell, column: 2 },
  output: { word: "File it makes", icon: FileOutput, column: 2 },
};
/** A server that is newer than this page can know a kind that is not above. It is drawn all the same. */
const kindOf = (kind: NodeKind) => KIND[kind] ?? { word: sentence(kind.replace(/_/g, " ")).replace(/\.$/, ""), icon: Box, column: 2 };
export const HEADS = { 0: "Starts or calls it", 1: "Automations", 2: "What they use" };

const WHY: Record<LinkKind, string> = {
  event: "starts", reads: "reads", writes: "writes", loads: "uses", exports: "makes", refreshes: "updates", notifies: "sends messages to", posts: "posts to", calls: "calls", embeds: "shows", submits: "sends forms to",
};
/** These begin work and carry nothing along. */
const STARTS = new Set<LinkKind>(["event"]);
const MARK: Record<Differs, ChangeMark | undefined> = { added: "new", changed: "changed", removed: "gone", unchanged: undefined };

/** "schedule 0 7 * * 1 UTC" is what the server says of an automation that runs by the clock. */
function sayDetail(text: string): string {
  const [, cron_spec, timezone] = /^schedule (\S+ \S+ \S+ \S+ \S+) (\S+)$/.exec(text) ?? [];
  return cron_spec && timezone ? saySchedule({ cron_spec, timezone }) : text;
}

function noteOf(n: AppNode): string | undefined {
  if (n.computed) return "Its name is known only when the automation runs";
  return (n.detail ?? []).map(sayDetail).join(", ") || undefined;
}

function changeOf(n: AppNode): DiagramNode["change"] {
  const mark = n.change && MARK[n.change];
  if (!mark) return undefined;
  return { mark, note: n.was_version && n.version ? `version ${n.was_version} to ${n.version}` : undefined };
}

const labelOf = (n: AppNode) => (n.computed ? `A ${kindOf(n.kind).word.toLowerCase()} chosen when it runs` : n.label);

/** Two links between the same two are one line: "reads and writes". */
function linesOf(links: AppLink[]): DiagramFacts["edges"] {
  const lines = new Map<string, { from: string; to: string; why: string[]; starts: boolean }>();
  for (const l of links) {
    const key = `${l.from}\n${l.to}`;
    const line = lines.get(key) ?? { from: l.from, to: l.to, why: [], starts: true };
    line.why.push(WHY[l.kind] ?? "uses");
    line.starts &&= STARTS.has(l.kind);
    lines.set(key, line);
  }
  return [...lines.values()].map((l) => ({ ...l, why: [...new Set(l.why)].join(" and ") }));
}

export function factsOf(d: AppDiagram): DiagramFacts {
  const problems = new Map((d.findings ?? []).filter((f) => f.node).map((f) => [f.node!, f]));
  const linked = new Set(d.links.flatMap((l) => [l.from, l.to]));
  const tables = d.nodes.some((n) => n.kind === "table");
  return {
    // The schema stands behind its tables, so it is drawn only where it has none.
    nodes: d.nodes.filter((n) => n.kind !== "schema" || !tables || linked.has(n.id) || problems.has(n.id)).map((n) => {
      const problem = problems.get(n.id);
      const { word, icon, column } = kindOf(n.kind);
      return {
        id: n.id, name: labelOf(n), kind: word, icon, column, note: noteOf(n), change: changeOf(n),
        ...(problem ? { status: { word: problem.blocks ? "Blocked" : "Warning", why: sentence(problem.message) } } : {}),
      };
    }),
    edges: linesOf(d.links),
  };
}

/** "3 items are different from release 14: 1 new, 2 changed." */
export function sayDifferent({ nodes, compared_with }: AppDiagram): string {
  const count = (c: Differs) => nodes.filter((n) => n.change === c).length;
  const [added, changed, removed] = [count("added"), count("changed"), count("removed")];
  const all = added + changed + removed;
  if (all === 0) return "Nothing is different.";
  const each = [[added, "new"], [changed, "changed"], [removed, "removed"]].filter(([n]) => n).map(([n, word]) => `${n} ${word}`).join(", ");
  return `${plural(all, "item")} ${all === 1 ? "is" : "are"} different from release ${compared_with}: ${each}.`;
}

const idOf = ({ id, part_id }: AppNode) => part_id ?? id.slice(id.indexOf(":") + 1);

/** Where one thing of the drawing opens, or "". */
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
