import { Bot, Clipboard, FileText, Globe, Hash, Package, Plug, Table2, UserRound, Webhook, Zap, type LucideIcon } from "lucide-react";
import { useState } from "react";

import { Diagram, type DiagramProps } from "@/components/ui/diagram";
import type { DiagramEdge, DiagramFacts, DiagramNode } from "@/lib/diagram";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const KINDS: Record<string, [string, LucideIcon]> = {
  hook: ["Webhook", Webhook], form: ["Form", Clipboard], auto: ["Automation", Zap], table: ["Table", Table2], site: ["Site", Globe],
  chan: ["Channel", Hash], conn: ["Connection", Plug], ai: ["Assistant", Bot], page: ["Page", FileText], asset: ["Asset", Package], person: ["Person", UserRound],
};

const node = (id: string, name: string, kind: string, column: number, more: Partial<DiagramNode> = {}): DiagramNode => {
  const [word, icon] = KINDS[kind]!;
  return { id, name, kind: word, icon, column, ...more };
};
const edge = (from: string, to: string, why?: string, more: Partial<DiagramEdge> = {}): DiagramEdge => ({ from, to, why, ...more });

const parts: DiagramFacts = {
  nodes: [
    node("h1", "new-shift", "hook", 0),
    node("f1", "Swap a shift", "form", 0),
    node("a1", "plan_shifts", "auto", 1, { note: "10 min ago", status: { word: "Done" } }),
    node("a2", "swap_shift", "auto", 1, { note: "2 hours ago", status: { word: "Done" } }),
    node("a3", "remind_people", "auto", 1, { note: "7 AM", status: { word: "Failed", why: "the channel was not found" } }),
    node("t1", "shifts", "table", 2, { note: "4,120 rows" }),
    node("t2", "people", "table", 2, { note: "229 rows" }),
    node("t3", "stores", "table", 2, { note: "41 rows" }),
    node("s1", "Shift planner", "site", 3),
    node("c1", "store-managers", "chan", 3),
  ],
  edges: [
    edge("h1", "a1", "starts it", { starts: true }), edge("f1", "a2", "starts it", { starts: true }),
    edge("a1", "t1", "writes"), edge("a1", "t2", "reads"), edge("a1", "t3", "reads"), edge("a2", "t1", "writes"),
    edge("a3", "t2", "reads"), edge("a3", "c1", "tells"), edge("t1", "s1", "shown in"), edge("t2", "s1", "shown in"),
  ],
};

const changes: Record<string, DiagramNode["change"]> = {
  a1: { mark: "changed", note: "reads one more table" },
  a3: { mark: "new", note: "reminds people the day before" },
  t3: { mark: "new" },
};
const versions: DiagramFacts = {
  nodes: [...parts.nodes.map((n) => ({ ...n, change: changes[n.id] })), node("t4", "shift_types", "table", 2, { note: "6 rows", change: { mark: "gone" } })],
  edges: [...parts.edges, edge("a2", "t4", "read")],
};

const calls: DiagramFacts = {
  nodes: [
    node("a1", "Priya Shah", "ai", 0, { note: "8,400 calls" }),
    node("a2", "Nightly store report", "auto", 0, { note: "3,100 calls" }),
    node("a3", "Jordan Lee", "ai", 0, { note: "940 calls" }),
    node("c1", "Weather service", "conn", 1, { note: "9,700 calls" }),
    node("c2", "Delivery service", "conn", 1, { note: "2,740 calls", status: { word: "Failed", why: "310 of 2,740 calls" } }),
    node("o1", "GET /forecast", "hook", 2, { note: "9,200 calls" }),
    node("o2", "POST /deliveries", "hook", 2, { note: "2,740 calls" }),
  ],
  edges: [
    edge("a1", "c1", undefined, { weight: 6600 }), edge("a1", "c2", undefined, { weight: 1800 }), edge("a2", "c1", undefined, { weight: 3100 }),
    edge("a3", "c2", undefined, { weight: 940 }), edge("c1", "o1", undefined, { weight: 9200 }), edge("c2", "o2", undefined, { weight: 2740 }),
  ],
};

const longest: DiagramFacts = {
  nodes: [node("k1", LONG_NAME, "page", 0), node("me", LONG_WORD, "page", 1, { note: "the one you look at" }), node("w1", "Return", "page", 2, { hidden: 2 }), node("w2", LONG_WORD, "person", 2)],
  edges: [edge("k1", "me", "“See the returns policy”"), edge("me", "w1", "explains"), edge("me", "w2", LONG_NAME)],
};

const AREAS = ["Finance", "Stores", "Sales", "People", "Shop", "Deliveries"];

/** 300 tables around one, in groups by area. */
const many: DiagramFacts = (() => {
  const nodes = [node("me", "sales.receipts_daily", "table", 2, { note: "the one you look at" })];
  const edges: DiagramEdge[] = [];
  const columns = [0, 1, 3, 4];
  for (let i = 0; i < 299; i++) {
    const column = columns[i % 4]!;
    const area = AREAS[Math.floor(i / 4) % 6]!;
    nodes.push(node(`n${i}`, `${area.toLowerCase()}.table_${i + 1}`, "table", column, { group: `${area}: tables`, status: i === 60 || i === 143 ? { word: "Failed", why: "did not run since Sunday" } : undefined }));
    if (column === 1) edges.push(edge(`n${i - 1}`, `n${i}`, "copied"), edge(`n${i}`, "me", "read"));
    if (column === 3) edges.push(edge("me", `n${i}`, "read"));
    if (column === 4) edges.push(edge(`n${i - 1}`, `n${i}`, "read"));
  }
  return { nodes, edges };
})();

/** One column is drawn of all that is known about it. */
const near: DiagramFacts = { nodes: parts.nodes.filter((n) => n.column === 1 || n.column === 2), edges: parts.edges.filter((e) => e.from.startsWith("a") && e.to.startsWith("t")) };
const single: DiagramFacts = { nodes: [node("p", "Returns policy", "page", 0)], edges: [] };
const nothing: DiagramFacts = { nodes: [], edges: [] };

const PARTS = {
  heads: ["Starts it", "Automations", "Tables", "Seen by people"],
  noun: ["part", "parts"],
  words: { start: "Nothing in this application.", end: "Nothing in this application." },
  none: "This application has no parts yet. Add an automation, a table or a site.",
} satisfies Partial<DiagramProps>;
const PAGES = { heads: ["Leads here", "This page", "It leads to"], words: { from: "Mentioned in", to: "Mentions", start: "Nothing mentions it yet.", end: "It mentions nothing." }, none: "This page is not connected with anything." };

function Opening(props: DiagramProps) {
  const [opened, setOpened] = useState("");
  return (
    <div className="grid w-full grid-cols-[minmax(0,1fr)] gap-2">
      <Diagram {...props} onOpen={(n) => setOpened(n.name)} canOpen={(n) => n.kind !== "Channel"} />
      <p data-opened className="text-xs text-muted-foreground">{opened && `This would open ${opened}.`}</p>
    </div>
  );
}

/** Fails once more, and then loads. */
function Failing() {
  const [tries, setTries] = useState(0);
  const [loading, setLoading] = useState(false);
  const again = () => {
    setLoading(true);
    setTimeout(() => { setLoading(false); setTries((t) => t + 1); }, 300);
  };
  return <Wide {...PARTS} title="Parts that failed to load" data={parts} loading={loading} failed={tries < 2} onRetry={again} />;
}

const Wide = (props: DiagramProps) => <div className="w-full min-w-0"><Diagram {...props} /></div>;

export const diagrams: GalleryEntry = {
  id: "diagrams",
  title: "Diagrams",
  covers: ["diagram", "diagram-drawing", "diagram-panel", "diagram-table"],
  use: "To show how things are connected over several steps: what an application is made of, where a table comes from, what a page is linked with.",
  avoid: "For one step only, two lists say it better. For numbers, use a chart.",
  specimens: [
    { name: "The parts of an application", show: () => <Opening {...PARTS} title="Components" data={parts} /> },
    { name: "One chosen", show: () => <Wide {...PARTS} title="One part" data={parts} start="a1" facts={() => <p className="text-xs text-muted-foreground">Runs when a shift is added.</p>} /> },
    { name: "Two versions", show: () => <Wide {...PARTS} title="Versions" data={versions} compared="Version 4 beside version 3." /> },
    { name: "300, in groups", show: () => <Wide title="Sources and dependents" heads={["Sources", "Made from", "This table", "Made with it", "Used in"]} none="Nothing is known about where this comes from or who uses it." data={many} /> },
    { name: "Calls, with wider lines for more", show: () => <Wide title="Calls between services, last 7 days" heads={["Who", "Connection", "Operation"]} words={{ from: "Called by", to: "Calls", start: "It begins here.", end: "It ends here." }} none="Nobody called anything in these 7 days." data={calls} /> },
    { name: "The longest names, and items the reader may not open", show: () => <Wide {...PAGES} title="Connections" data={longest} start="me" /> },
    { name: "A part of what is known", show: () => <Wide {...PARTS} title="Near by" data={near} known={parts} start="a3" /> },
    { name: "One, and none", show: () => <div className="grid w-full grid-cols-[minmax(0,1fr)] gap-3.5"><Diagram {...PAGES} title="A page alone" data={single} /><Diagram {...PARTS} title="No parts" data={nothing} /></div> },
    { name: "Loading and failed", show: () => <div className="grid w-full grid-cols-[minmax(0,1fr)] gap-3.5"><Diagram {...PARTS} title="Parts that load" data={nothing} loading /><Failing /></div> },
  ],
};
