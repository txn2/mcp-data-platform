import type { CodePlace, FlowGraph, FlowStep } from "@/api/automations/flow";

// The steps in the order in which they are done, one inside the other: what is
// done only if something is so, what is repeated, what a function does. The
// server gives places and the ways between them, in the order of the code.

export type Item =
  | { kind: "step"; id: string; step: FlowStep; no: number }
  | { kind: "if"; id: string; text: string; line: number; yes: Item[]; no: Item[] }
  | { kind: "loop" | "function"; id: string; text: string; caption: string; line: number; items: Item[] }
  | { kind: "stop" | "return"; id: string; text: string; line: number }
  /** The rest of what is around it is left out. */
  | { kind: "leave"; id: string }
  /** One of several ways in which it can be started. */
  | { kind: "start"; id: string; text: string; items: Item[] };

type Structure = NonNullable<FlowGraph["structure"]>;
type StepItem = Extract<Item, { kind: "step" }>;

class Builder {
  private no = 0;
  private readonly at: Map<string, number>;
  private readonly boxes: Map<string, NonNullable<Structure["boxes"]>[number]>;
  /** Steps that have no place of their own in the code, such as the table that is made of a file. */
  private readonly beside: FlowStep[];

  constructor(private readonly s: Structure, private readonly steps: FlowStep[]) {
    this.at = new Map(s.nodes.map((n, i) => [n.id, i]));
    this.boxes = new Map((s.boxes ?? []).map((b) => [b.id, b]));
    const placed = new Set(s.nodes.map((n) => n.step));
    this.beside = steps.filter((n) => !placed.has(n.id));
  }

  whole(): Item[] {
    const { nodes } = this.s;
    const first = this.beside.filter((n) => n.role === "input").map((n) => this.step(n));
    const starts = nodes.flatMap((n, i) => (n.kind === "start" ? [i] : []));
    if (starts.length < 2) return [...first, ...this.range(0, nodes.length, undefined)];
    return [...first, ...starts.map((from, i): Item => ({ kind: "start", id: nodes[from]!.id, text: nodes[from]!.label ?? "", items: this.range(from, starts[i + 1] ?? nodes.length, undefined) }))];
  }

  private step(step: FlowStep): StepItem {
    this.no += 1;
    return { kind: "step", id: step.id, step, no: this.no };
  }

  /** The box around a place that stands directly in `box`. */
  private outer(place: CodePlace, box: string | undefined): string | undefined {
    let last: string | undefined;
    for (let b = place.box; b && b !== box; b = this.boxes.get(b)?.parent) last = b;
    return last;
  }

  private isIn(place: CodePlace | undefined, box: string | undefined): boolean {
    if (!box) return place !== undefined;
    for (let b = place?.box; b; b = this.boxes.get(b)?.parent) if (b === box) return true;
    return false;
  }

  private range(from: number, to: number, box: string | undefined): Item[] {
    const out: Item[] = [];
    let i = from;
    while (i < to) {
      const place = this.s.nodes[i]!;
      const inner = this.outer(place, box);
      if (inner) {
        const end = this.endOf(i, to, inner);
        out.push(this.box(inner, i, end));
        i = end;
      } else if (place.kind === "if") {
        i = this.decide(place, i, to, box, out);
      } else {
        out.push(...this.simple(place));
        i += 1;
      }
    }
    return out;
  }

  private endOf(from: number, to: number, box: string): number {
    let i = from;
    while (i < to && this.isIn(this.s.nodes[i], box)) i += 1;
    return i;
  }

  private box(id: string, from: number, to: number): Item {
    const b = this.boxes.get(id)!;
    return { kind: b.kind === "loop" ? "loop" : "function", id, text: b.label ?? "", caption: b.caption ?? "", line: b.line ?? 0, items: this.range(from, to, id) };
  }

  private simple(place: CodePlace): Item[] {
    if (place.kind === "stop" || place.kind === "return") return [{ kind: place.kind, id: place.id, text: place.label ?? "", line: place.line ?? 0 }];
    const step = place.kind === "step" && this.steps.find((n) => n.id === place.step);
    if (!step) return [];
    return [step, ...this.beside.filter((n) => n.role !== "input" && n.line === step.line)].map((n) => this.step(n));
  }

  /** Where one answer to a question leads, or undefined when that is outside of `box`. */
  private way(id: string, label: string, box: string | undefined): number | undefined {
    const to = this.s.edges.find((e) => e.from === id && e.label === label)?.to;
    const i = to === undefined ? undefined : this.at.get(to);
    return i !== undefined && this.isIn(this.s.nodes[i], box) ? i : undefined;
  }

  /** The first place after `end` that something in between leads to. */
  private joins(from: number, end: number, to: number, box: string | undefined): number | undefined {
    const inside = new Set(this.s.nodes.slice(from, end).map((n) => n.id));
    const next = this.s.edges.filter((e) => inside.has(e.from)).map((e) => this.at.get(e.to)!).filter((i) => i >= end && i < to && this.isIn(this.s.nodes[i], box));
    return next.length > 0 ? Math.min(...next) : undefined;
  }

  /** Adds a question with what is done for each answer, and says where it goes on. */
  private decide(place: CodePlace, at: number, to: number, box: string | undefined, out: Item[]): number {
    const yes = this.way(place.id, "yes", box);
    const no = Math.min(this.way(place.id, "no", box) ?? to, to);
    const leave: Item = { kind: "leave", id: `${place.id}:leave` };
    const item = (yesItems: Item[], noItems: Item[]) => out.push({ kind: "if", id: place.id, text: place.label ?? "", line: place.line ?? 0, yes: yesItems, no: noItems });
    if (yes !== at + 1) {
      // Nothing is done for "yes" but to go somewhere else.
      if (yes === undefined) {
        item([leave], []);
        return at + 1;
      }
      item([], this.range(at + 1, Math.min(yes, to), box));
      return Math.min(yes, to);
    }
    const join = this.joins(yes, no, to, box);
    const first = this.range(yes, no, box);
    if (join === undefined || join === no) {
      const leaves = join === undefined && !["stop", "return"].includes(this.s.nodes[no - 1]!.kind);
      item(leaves && no < to ? [...first, leave] : first, []);
      return no;
    }
    item(first, this.range(no, join, box));
    return join;
  }
}

/** The steps of a version, or none when its code cannot be read. */
export const treeOf = ({ structure, nodes }: Pick<FlowGraph, "structure" | "nodes">): Item[] => (structure ? new Builder(structure, nodes).whole() : []);

/** Everything in it, from the first to the last. */
export function flat(items: Item[]): Item[] {
  return items.flatMap((x) => {
    if (x.kind === "if") return [x, ...flat(x.yes), ...flat(x.no)];
    return "items" in x ? [x, ...flat(x.items)] : [x];
  });
}

export const stepsIn = (items: Item[]): StepItem[] => flat(items).filter((x): x is StepItem => x.kind === "step");

/** A function with more steps than this is closed until somebody opens it. */
const MANY = 8;

/** The functions that begin closed. What is around `open` is never closed. */
export function closedAtFirst(items: Item[], open?: string): Set<string> {
  return new Set(flat(items).filter((x) => x.kind === "function" && stepsIn(x.items).length > MANY && !flat(x.items).some((y) => y.id === open)).map((x) => x.id));
}
