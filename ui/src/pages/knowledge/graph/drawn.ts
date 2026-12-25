import type { HowLinked, WebAnswer, WebEdge, WebNode } from "@/api/portal/hooks/knowledgeWeb";
import type { DiagramEdge, DiagramFacts, DiagramNode } from "@/lib/diagram";
import { KINDS, OTHER } from "../parts/refKinds";
import type { GraphView } from "./address";

// What the drawing shows of what the server answered: which column an item
// stands in, what it stands together with, and which items are left out.

const HOW: Record<HowLinked, string> = {
  text: "in its text", hand: "added by hand", insight: "from an insight", reads: "reads", made_from: "made from", makes: "makes", uses: "uses",
};

export const sayHow = (how: HowLinked[]) => how.map((h) => HOW[h] ?? "").filter(Boolean).join(", ");

const PAGE = "knowledge_page";
const kindOf = (node: WebNode) => KINDS[node.kind] ?? OTHER;

const noteOf = (node: WebNode, middle: string) => {
  if (node.ref === middle) return "in the middle";
  return node.state === "unknown" ? "not in the catalog" : undefined;
};

const nodeOf = (node: WebNode, column: number, middle = "", group?: string): DiagramNode => ({
  id: node.ref,
  name: node.name,
  kind: kindOf(node).one,
  icon: kindOf(node).icon,
  column,
  group,
  note: noteOf(node, middle),
  change: node.state === "deleted" ? { mark: "gone", note: "something still links to it" } : undefined,
  hidden: node.hidden || undefined,
});

const edgeOf = ({ from, to, how }: WebEdge): DiagramEdge => ({ from, to, why: sayHow(how) });

/** The lines between items that are both drawn. */
const linesOf = (edges: WebEdge[], nodes: DiagramNode[]) => {
  const drawn = new Set(nodes.map((n) => n.id));
  return edges.filter((e) => drawn.has(e.from) && drawn.has(e.to)).map(edgeOf);
};

/** The item in the middle of an answer about what is around one. */
export const middleOf = (answer: WebAnswer | undefined) => answer?.nodes.find((n) => n.step === 0);

/** How far each item is from the middle: to the left what refers to it, to the right what it refers to. Further out an item stays on the side of the one that leads to it. */
export function sidesOf(edges: WebEdge[], middle: string): Map<string, number> {
  const next = new Map<string, [ref: string, side: number][]>();
  const put = (at: string, ref: string, side: number) => next.set(at, [...(next.get(at) ?? []), [ref, side]]);
  for (const { from, to } of edges) {
    put(from, to, 1);
    put(to, from, -1);
  }
  const sides = new Map([[middle, 0]]);
  for (const at of sides.keys()) {
    const side = sides.get(at)!;
    for (const [ref, way] of next.get(at) ?? []) if (!sides.has(ref)) sides.set(ref, side + (Math.sign(side) || way));
  }
  return sides;
}

export function aroundFacts(answer: WebAnswer, off: string[]): DiagramFacts {
  const middle = middleOf(answer)?.ref ?? "";
  const sides = sidesOf(answer.edges, middle);
  const nodes = answer.nodes.filter((n) => n.ref === middle || !off.includes(n.kind)).map((n) => nodeOf(n, sides.get(n.ref) ?? 0, middle, n.ref === middle ? undefined : kindOf(n).many));
  return { nodes, edges: linesOf(answer.edges, nodes) };
}

const further = (n: number, side: "to" | "from") => {
  if (n === 1) return side === "to" ? "It refers to" : "Refers to it";
  return `${n} steps away`;
};

export const AROUND_HEADS: Record<number, string> = { 0: "This one", 1: further(1, "to"), 2: further(2, "to"), 3: further(3, "to"), [-1]: further(1, "from"), [-2]: further(2, "from"), [-3]: further(3, "from") };

const COLUMNS: Record<string, number> = { [PAGE]: 0, glossary_term: 1, glossary_node: 1, tag: 1, domain: 1, data_product: 1, asset: 3, collection: 3, script: 3, prompt: 3 };
const SOURCES = 2;
export const ALL_HEADS = ["Knowledge pages", "Terms and tags", "Tables and resources", "Assets and automations"];

const linkedOf = (edges: WebEdge[]) => new Set(edges.flatMap((e) => [e.from, e.to]));

/** A page is alone when nothing is linked with it, also nothing that the reader cannot open. */
const isAlone = (node: WebNode, linked: Set<string>) => node.kind === PAGE && !node.hidden && !linked.has(node.ref);

/** What "Only" leaves. */
export function narrowed({ nodes, edges }: WebAnswer, only: GraphView["only"]): WebNode[] {
  if (only === "alone") {
    const linked = linkedOf(edges);
    return nodes.filter((n) => isAlone(n, linked));
  }
  if (only === "deleted") {
    const gone = new Set(nodes.filter((n) => n.state === "deleted").map((n) => n.ref));
    const linking = new Set(edges.flatMap((e) => (gone.has(e.to) ? [e.from] : [])));
    return nodes.filter((n) => gone.has(n.ref) || linking.has(n.ref));
  }
  return nodes;
}

export function allFacts(answer: WebAnswer, { only, off }: Pick<GraphView, "only" | "off">): DiagramFacts {
  const groupOf = (n: WebNode) => (n.tags?.[0] ? `${kindOf(n).many}: ${n.tags[0]}` : kindOf(n).many);
  const nodes = narrowed(answer, only).filter((n) => !off.includes(n.kind)).map((n) => nodeOf(n, COLUMNS[n.kind] ?? SOURCES, "", groupOf(n)));
  return { nodes, edges: linesOf(answer.edges, nodes) };
}

export const wayFacts = (answer: WebAnswer): DiagramFacts => ({ nodes: answer.nodes.map((n, i) => nodeOf(n, i)), edges: answer.edges.map(edgeOf) });

export const wayHeads = (count: number): Record<number, string> =>
  Object.fromEntries(Array.from({ length: count }, (_, i) => [i, i === 0 ? "From here" : i === count - 1 ? "To here" : `Step ${i}`]));

const VERBS: Partial<Record<HowLinked, string>> = { reads: "reads", makes: "makes", made_from: "is made from", uses: "uses" };
const REASONS: Partial<Record<HowLinked, string>> = { text: ", in its text", hand: ", added by hand", insight: ", from an insight" };

/** Each step of a way as a sentence. */
export function saySteps({ nodes, edges }: WebAnswer): string[] {
  const nameOf = (ref: string) => `“${nodes.find((n) => n.ref === ref)?.name ?? "An item"}”`;
  return edges.map(({ from, to, how }) => `${nameOf(from)} ${how.map((h) => VERBS[h]).find(Boolean) ?? "refers to"} ${nameOf(to)}${how.map((h) => REASONS[h]).find(Boolean) ?? ""}.`);
}

/** How many there are of each kind, in the order of the columns. */
export function countKinds(nodes: WebNode[]): { kind: string; count: number }[] {
  const counts = new Map<string, number>();
  for (const n of nodes) counts.set(n.kind, (counts.get(n.kind) ?? 0) + 1);
  const column = (kind: string) => COLUMNS[kind] ?? SOURCES;
  const order = Object.keys(KINDS).sort((a, b) => column(a) - column(b));
  const place = (kind: string) => (order.indexOf(kind) + order.length + 1) % (order.length + 1);
  return [...counts].map(([kind, count]) => ({ kind, count })).sort((a, b) => place(a.kind) - place(b.kind));
}
