import type { WebEdge, WebNode } from "@/api/portal/hooks/knowledgeWeb";
import { kindOfRef } from "@/pages/knowledge/parts/refKinds";
import { livePages, refsOf } from "./pages";
import { sampleNetwork } from "./knowledgeSample";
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

const node = (ref: string, name: string, more: Partial<WebNode> = {}): WebNode => ({ ref, kind: kindOfRef(ref), name, ...more });

/** Everything, with what a run of an automation made. */
export function mockWeb(): Web {
  const nodes = new Map<string, WebNode>();
  const edges: WebEdge[] = [];
  const put = (n: WebNode) => { if (!nodes.has(n.ref)) nodes.set(n.ref, n); };
  for (const p of livePages()) nodes.set(`${PAGE}${p.id}`, node(`${PAGE}${p.id}`, p.title));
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
        nodes.get(script)!.hidden = (nodes.get(script)!.hidden ?? 0) + 1;
        continue;
      }
      put(node(ref, item.name ?? mockAssets.find((a) => a.id === item.target_id)?.name ?? item.target_id));
      edges.push({ from: script, to: ref, how: ["makes"] });
    }
  }
  return { nodes, edges };
}

const SIZES = { few: [0, 0], usual: [560, 1450], large: [1500, 5000] } as const;

/**
 * What the graph shows: the items of the mock pages, and a sample network.
 * localStorage["mock-graph"] = "few" is without the sample, "large" as large as
 * the server answers, and "none" has nothing at all.
 */
export function mockNetwork(): Web {
  const size = globalThis.localStorage?.getItem("mock-graph") ?? "usual";
  if (size === "none") return { nodes: new Map(), edges: [] };
  const web = mockWeb();
  const [items, links] = SIZES[size as keyof typeof SIZES] ?? SIZES.usual;
  if (!items) return web;
  const more = sampleNetwork(items, links);
  if (size === "large") return { nodes: new Map(more.nodes.map((n) => [n.ref, n])), edges: more.edges };
  return { nodes: new Map([...web.nodes, ...more.nodes.map((n) => [n.ref, n] as const)]), edges: [...web.edges, ...more.edges] };
}
