import type { WebEdge, WebNode } from "@/api/portal/hooks/knowledgeWeb";
import { kindOfRef } from "@/pages/knowledge/parts/refKinds";
import { livePages, refsOf } from "./pages";
import { mockAssets } from "./assets";
import { producedByScript } from "./producers";
import { SEEDS } from "./automations/seed";

// How the pages of Knowledge, and what they name, belong together (#3335). It
// is read from the texts and references of the mock pages, as the server does.

const PAGE = "mcp:knowledge_page:";
const HIDDEN = new Set(["mcp:collection:col-001"]);

export interface Web {
  nodes: Map<string, WebNode>;
  edges: WebEdge[];
}

const node = (ref: string, name: string, more: Partial<WebNode> = {}): WebNode => ({ ref, kind: kindOfRef(ref), name, hidden: 0, ...more });

/** Everything, with what a run of an automation made. */
export function mockWeb(): Web {
  const nodes = new Map<string, WebNode>();
  const edges: WebEdge[] = [];
  const put = (n: WebNode) => { if (!nodes.has(n.ref)) nodes.set(n.ref, n); };
  for (const p of livePages()) nodes.set(`${PAGE}${p.id}`, node(`${PAGE}${p.id}`, p.title, { tags: p.tags }));
  for (const p of livePages()) {
    for (const r of refsOf(p)) {
      put(node(r.urn, r.label, r.exists ? {} : { state: "deleted" }));
      edges.push({ from: `${PAGE}${p.id}`, to: r.urn, how: [r.source === "inline" ? "text" : "hand"] });
    }
  }
  for (const [id, made] of Object.entries(producedByScript)) {
    const script = `mcp:script:${id}`;
    put(node(script, SEEDS.find((s) => s.id === id)?.name ?? id));
    for (const item of made.filter((m) => !m.deleted)) {
      const ref = `mcp:${item.target_kind}:${item.target_id}`;
      if (HIDDEN.has(ref)) {
        nodes.get(script)!.hidden += 1;
        continue;
      }
      put(node(ref, item.name ?? mockAssets.find((a) => a.id === item.target_id)?.name ?? item.target_id));
      edges.push({ from: script, to: ref, how: ["makes"] });
    }
  }
  return { nodes, edges };
}

const beside = ({ edges }: Web, ref: string) => edges.flatMap((e) => (e.from === ref ? [e.to] : e.to === ref ? [e.from] : []));

/** How many steps each item is away from one, as far as asked. */
export function stepsFrom(web: Web, ref: string, most: number): Map<string, number> {
  const steps = new Map([[ref, 0]]);
  let edge = [ref];
  for (let step = 1; step <= most && edge.length; step += 1) {
    edge = edge.flatMap((at) => beside(web, at)).filter((next) => !steps.has(next) && steps.set(next, step));
  }
  return steps;
}

/** The shortest way between two items, or undefined. */
export function wayBetween(web: Web, from: string, to: string): string[] | undefined {
  const steps = stepsFrom(web, from, 10);
  if (!steps.has(to)) return undefined;
  const way = [to];
  while (way[0] !== from) way.unshift(beside(web, way[0]!).find((n) => steps.get(n) === steps.get(way[0]!)! - 1)!);
  return way;
}

/** What is reached going only one way. */
export function reached(web: Web, ref: string, way: "before" | "after"): number {
  const found = new Set([ref]);
  let edge = [ref];
  while (edge.length) {
    edge = web.edges.flatMap((e) => (way === "after" ? (edge.includes(e.from) ? [e.to] : []) : edge.includes(e.to) ? [e.from] : [])).filter((n) => !found.has(n) && found.add(n));
  }
  return found.size - 1;
}

