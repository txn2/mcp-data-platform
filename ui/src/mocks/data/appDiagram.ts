import type { AppDiagram, AppLink, AppNode, NodeKind } from "@/api/applications/parts";
import type { PartKind } from "@/api/applications/types";
import { newestPins, pinsAt, type MockApp } from "./apps";
import { warehouseId, WAREHOUSE_READS, WAREHOUSE_TABLES, WAREHOUSE_WRITES } from "./appsWarehouse";

// How the parts of an application are linked, as GET .../diagram answers. What
// the shop uses moves with the versions, so that a comparison has something to
// show: a later report names its output, and the first release tells nobody.

type Pins = Record<string, number>;

const REPORT = "script:script-001";
const API = "script:script-002";
const CLOSE = "script:script-005";
const table = (schema: string, name: string) => ({ id: `table:acme-shop/${schema}.${name}`, kind: "table" as const, label: name, group: "schema", part: false, computed: false, detail: [] });
const other = (id: string, kind: NodeKind, label: string, more: Partial<AppNode> = {}): AppNode => ({ id, kind, label, group: "outside", part: false, computed: false, detail: [], ...more });

function shop(version: number, pins: Pins): { nodes: AppNode[]; links: AppLink[] } {
  const [orders, refunds] = [table("shop", "orders"), table("shop", "refunds")];
  const report = pins[REPORT] ?? 0;
  const named = report >= 5;
  const output = named ? other("output:weekly-summary", "output", "weekly-summary") : other("computed:out0", "output", "output named when it runs", { computed: true });
  const nodes = [orders, refunds, other("library:report-format", "library", "report-format"), output, other("site:shop-web", "site", "shop-web", { part: true, group: "application", detail: ["dev", "prod"] })];
  const links: AppLink[] = [
    { from: "source:billing-events", to: CLOSE, kind: "event" },
    { from: API, to: orders.id, kind: "writes" },
    { from: REPORT, to: orders.id, kind: "reads" },
    { from: REPORT, to: refunds.id, kind: "reads" },
    { from: REPORT, to: "asset:ast-001", kind: "refreshes" },
    { from: REPORT, to: "library:report-format", kind: "loads", detail: named ? "v3" : "v2" },
    { from: REPORT, to: output.id, kind: "exports" },
    { from: "site:shop-web", to: API, kind: "calls", detail: "orders" },
  ];
  if (pins["script:script-006"]) links.push({ from: "script:script-006", to: orders.id, kind: "reads" }, { from: "script:script-006", to: orders.id, kind: "writes" });
  if (version !== 1) {
    nodes.push(other("channel:ops-alerts", "channel", "ops-alerts"));
    links.push({ from: REPORT, to: "channel:ops-alerts", kind: "notifies" });
  }
  return { nodes, links };
}

function warehouse(): { nodes: AppNode[]; links: AppLink[] } {
  const at = (j: number) => `table:acme-shop/wh.${WAREHOUSE_TABLES[j]}`;
  const to = (kind: "reads" | "writes", all: number[][]) => all.flatMap((tables, i) => tables.map((j) => ({ from: `script:${warehouseId(i)}`, to: at(j), kind })));
  return { nodes: WAREHOUSE_TABLES.map((name) => table("wh", name)), links: [...to("reads", WAREHOUSE_READS), ...to("writes", WAREHOUSE_WRITES), { from: "source:stock-events", to: `script:${warehouseId(6)}`, kind: "event" }] };
}

const NODE: Record<PartKind, NodeKind> = { script: "script", asset: "asset", source: "source", schema: "schema", site: "site" };

function draw(app: MockApp, version: string, number: number, pins: Pins): AppDiagram {
  const nodes: AppNode[] = app.parts.filter((p) => p.kind !== "site" && (p.latest_version === null || pins[`${p.kind}:${p.id}`])).map((p) => ({
    id: `${p.kind}:${p.id}`, kind: NODE[p.kind], label: p.name ?? p.id, group: p.kind === "schema" ? "schema" : "application", part: true, part_id: p.id, version: pins[`${p.kind}:${p.id}`], computed: false,
    detail: (p.schedules ?? []).map((s) => `schedule ${s.cron_spec} ${s.timezone}`),
  }));
  const { nodes: more, links } = app.application.name === "shop" ? shop(number, pins) : app.application.name === "warehouse" ? warehouse() : { nodes: [], links: [] };
  const there = new Set([...nodes, ...more].map((n) => n.id));
  return { version, nodes: [...nodes, ...more], links: links.filter((l) => there.has(l.from) && there.has(l.to)), findings: app.findings };
}

const linkKey = (l: AppLink) => [l.from, l.to, l.kind].join(" ");

/** Marks what is not as it was. What is gone stays in the drawing. */
function compared(next: AppDiagram, old: AppDiagram): AppDiagram {
  const [had, has] = [new Map(old.nodes.map((n) => [n.id, n])), new Set(next.nodes.map((n) => n.id))];
  const [hadLink, hasLink] = [new Map(old.links.map((l) => [linkKey(l), l])), new Set(next.links.map(linkKey))];
  const node = (n: AppNode): AppNode => {
    const was = had.get(n.id);
    if (!was) return { ...n, change: "added" };
    return was.version === n.version ? { ...n, change: "unchanged" } : { ...n, change: "changed", was_version: was.version };
  };
  const link = (l: AppLink): AppLink => {
    const was = hadLink.get(linkKey(l));
    if (!was) return { ...l, change: "added" };
    return was.detail === l.detail ? { ...l, change: "unchanged" } : { ...l, change: "changed", was_detail: was.detail };
  };
  return {
    ...next, compared_with: old.version,
    nodes: [...next.nodes.map(node), ...old.nodes.filter((n) => !has.has(n.id)).map((n) => ({ ...n, change: "removed" as const }))],
    links: [...next.links.map(link), ...old.links.filter((l) => !hasLink.has(linkKey(l))).map((l) => ({ ...l, change: "removed" as const }))],
  };
}

export function mockDiagram(app: MockApp, version: string, compare: string | null): AppDiagram {
  const at = (v: string) => {
    if (v === "latest") return draw(app, v, 0, newestPins(app));
    const number = v === "current" ? app.application.current_release : Number(v);
    return draw(app, v, number, pinsAt(app, number));
  };
  return compare ? compared(at(version), at(compare)) : at(version);
}
