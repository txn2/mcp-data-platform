import type { FlowNode, FlowStructure, ScriptFlow, StructBox, StructEdge, StructNode } from "./graph";

// The order a script runs in (#1972): what each node says and which helper
// boxes are folded.

// ViewNode is a node as drawn: a structure node, or a folded helper box drawn
// as one node in its place.
export type ViewNode =
  | (StructNode & { folded?: undefined })
  | { id: string; kind: "fn"; label: string; caption?: string; box?: string; line: number; folded: StructBox };

export interface StructureView {
  nodes: ViewNode[];
  edges: StructEdge[];
  boxes: StructBox[];
}

// COLLAPSE_AT is how many nodes a helper box holds before it opens folded.
export const COLLAPSE_AT = 8;

// ancestors is every box a box or node sits in, innermost first.
function ancestors(s: FlowStructure, box: string | undefined): string[] {
  const parent = new Map(s.boxes.map((b) => [b.id, b.parent]));
  const out: string[] = [];
  for (let b = box; b; b = parent.get(b)) out.push(b);
  return out;
}

// nodesIn counts the nodes a box holds, nested boxes included.
export function nodesIn(s: FlowStructure, boxId: string): number {
  return s.nodes.filter((n) => ancestors(s, n.box).includes(boxId)).length;
}

// defaultFolded is the helper boxes that are drawn folded: those holding more
// than COLLAPSE_AT nodes.
export function defaultFolded(s: FlowStructure): Set<string> {
  return new Set(s.boxes.filter((b) => b.kind === "function" && nodesIn(s, b.id) > COLLAPSE_AT).map((b) => b.id));
}

// fold draws each folded box as one node: whatever it holds is replaced by
// it, and the edges into and out of what it holds are its edges.
export function fold(s: FlowStructure, folded: Set<string>): StructureView {
  const outermost = (box: string | undefined): string | undefined => {
    let hit: string | undefined;
    for (const b of ancestors(s, box)) if (folded.has(b)) hit = b;
    return hit;
  };
  const rep = new Map<string, string>();
  const nodes: ViewNode[] = [];
  for (const n of s.nodes) {
    const f = outermost(n.box);
    if (f) rep.set(n.id, f);
    else nodes.push(n);
  }
  const boxes: StructBox[] = [];
  for (const b of s.boxes) {
    const f = outermost(b.id);
    if (!f) boxes.push(b);
    else if (f === b.id && !outermost(b.parent)) nodes.push(foldedNode(b));
  }
  return { nodes, edges: foldEdges(s.edges, rep), boxes };
}

// foldedNode is a folded helper box drawn as one node.
function foldedNode(b: StructBox): ViewNode {
  return { id: b.id, kind: "fn", label: b.label, caption: b.caption, box: b.parent, line: b.line, folded: b };
}

// foldEdges moves each edge's ends onto the folded box that holds them,
// dropping the edges that fall inside one and keeping one of each left.
function foldEdges(edges: StructEdge[], rep: Map<string, string>): StructEdge[] {
  const seen = new Set<string>();
  const out: StructEdge[] = [];
  for (const e of edges) {
    const from = rep.get(e.from) ?? e.from;
    const to = rep.get(e.to) ?? e.to;
    const key = `${from}>${to}>${e.label ?? ""}`;
    if (from === to || seen.has(key)) continue;
    seen.add(key);
    out.push({ ...e, from, to });
  }
  return out;
}

// FIXED_TEXT is what the nodes that carry no label say.
const FIXED_TEXT: Partial<Record<ViewNode["kind"], string>> = {
  start: "Start",
  end: "End",
  return: "Returns early",
};

// nodeText is what a node says, in the words agreed for #1972.
export function nodeText(n: ViewNode, graph?: ScriptFlow): string {
  const labelled = labelledText(n);
  if (labelled !== undefined) return labelled;
  const fixed = FIXED_TEXT[n.kind];
  if (fixed) return fixed;
  if (n.kind === "fn") return n.label;
  return stepCard(n, graph)?.title ?? n.label ?? "platform call";
}

// labelledText is what a start, stop or if says around its label. A script
// with several entries draws one start for each, named by the function the
// platform calls there (#3243).
function labelledText(n: ViewNode): string | undefined {
  if (n.kind === "start" && n.label) return `Start: ${n.label}`;
  if (n.kind === "stop") return n.label ? `Stops: ${n.label}` : "Stops";
  if (n.kind === "if") return `If ${n.label ?? ""}`;
  return undefined;
}

// stepCard is the value graph's card a step node draws.
export function stepCard(n: ViewNode, graph?: ScriptFlow): FlowNode | undefined {
  if (n.kind !== "step" || !n.step || !graph) return undefined;
  return graph.nodes.find((c) => c.id === n.step);
}

// boxText is a box's heading: a loop says it repeats, a function its
// signature.
export function boxText(b: StructBox): string {
  return b.kind === "loop" ? `Repeats: ${b.label}` : b.label;
}
