import type { FlowGraph, FlowStep, StepWords } from "@/api/automations/flow";
import { wordsOf } from "./stepWords";
import { distinct, inOutOf, type InOut } from "./things";
import { flat, stepsIn, type Item, type StepItem } from "./tree";

// The steps as the page draws them, one below the other: a step, a place where
// the run stops, a choice, and in a long automation the stages that hold them.

interface Around {
  /** "Only when there are orders", from the outermost to the innermost. */
  when: string[];
  /** "Once for each order" */
  loops: string[];
}

export type Line =
  | ({ kind: "step"; id: string; item: StepItem; says: string } & InOut & Around)
  | ({ kind: "stop" | "return"; id: string; says: string } & Around)
  | { kind: "choice"; id: string; says: string }
  | { kind: "start"; id: string; says: string }
  | ({ kind: "stage"; id: string; says: string; lines: Line[]; first: number; last: number } & InOut & Around);

export type Stage = Extract<Line, { kind: "stage" }>;
export type StepLine = Extract<Line, { kind: "step" }>;

const BLANK: Around = { when: [], loops: [] };
/** With more steps than this they are grouped in stages. */
export const LONG = 8;
const STAGE_FROM = 2;

export const withoutStop = (text: string) => text.replace(/(?<![.…])\.$/, "");
const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
const small = (text: string) => (/^[A-Z][a-z]/.test(text) ? text.charAt(0).toLowerCase() + text.slice(1) : text);

const CONDITION = /^(only|if|when|unless|where|while|for)\b/i;

/** When a step is done, in the words of the comment above the condition. */
function sayWhen(caption: string): string {
  const text = withoutStop(caption);
  if (!text) return "Only in some cases";
  return CONDITION.test(text) ? text : `Only in some cases: ${small(text)}`;
}

const EACH = /^for ([a-z][a-z_]{2,}) in /;
/** "Once for each order" where the code names what it goes through. */
export function sayLoop({ caption, text }: { caption: string; text: string }): string {
  if (caption) return withoutStop(caption);
  const name = EACH.exec(text)?.[1];
  return name ? `Once for each ${name.replace(/_/g, " ")}` : "Repeated";
}

const nameOf = (signature: string) => capital((signature.split("(")[0] ?? "").replace(/^_+/, "").replace(/_/g, " "));

const STARTS: [RegExp, string][] = [
  [/^form_spec\b/, "When its form is opened"],
  [/^form_/, "When its form is sent"],
  [/^handle\b/, "When its address is called or an event arrives"],
  [/^route\b/, "When a request to its site arrives"],
  [/^main\b/, "When it runs"],
];
/** An automation with several ways to start has the steps of each below this line. */
const sayStart = (label: string) => STARTS.find(([is]) => is.test(label))?.[1] ?? "When it runs";

const sayStop = (caption: string | undefined) => (caption ? `Stops with the error “${withoutStop(caption)}”` : "Stops with an error");
const sayEnd = (caption: string | undefined) => (caption ? `Ends here: ${small(withoutStop(caption))}` : "Ends here");

type Boxed = Extract<Item, { kind: "loop" | "function" }>;
type Names = Record<string, StepWords> | undefined;

/** What a step does: what its author wrote about it, else what its call does. */
export const saysOf = ({ step, caption }: StepItem, names: Names): string => withoutStop(caption || step.purpose || wordsOf(step, names).name);

class Lines {
  constructor(private readonly graph: Pick<FlowGraph, "nodes" | "edges">, private readonly names: Names, private readonly long: boolean, private readonly all: number, private readonly starts: number) {}

  private readonly words = (step: FlowStep) => wordsOf(step, this.names);

  /** A function or a repetition of a long automation, unless it holds everything there is. */
  private isStage(item: Boxed, inStage: boolean): boolean {
    if (inStage || !this.long) return false;
    const n = stepsIn(item.items).length;
    const onlyFunction = item.kind === "loop" && item.items.length === 1 && item.items[0]!.kind === "function";
    return n >= STAGE_FROM && n < this.all && !onlyFunction;
  }

  private stage(item: Boxed, around: Around): Line {
    const steps = stepsIn(item.items);
    const loops = item.kind === "loop" ? [...around.loops, sayLoop(item)] : around.loops;
    const lines = this.of(item.items, BLANK, true);
    const both = steps.map((s) => inOutOf(s, this.graph, this.words));
    const says = item.kind === "function" ? withoutStop(item.caption) || nameOf(item.text) : withoutStop(item.caption) || saysOf(steps[0]!, this.names);
    return { kind: "stage", id: item.id, says, lines, first: steps[0]!.no, last: steps[steps.length - 1]!.no, reads: distinct(both.flatMap((x) => x.reads)), writes: distinct(both.flatMap((x) => x.writes)), when: around.when, loops: item.kind === "loop" && item.caption ? around.loops : loops };
  }

  private choice(item: Extract<Item, { kind: "if" }>, around: Around, inStage: boolean): Line[] {
    const seen = (items: Item[]) => items.some((x) => x.kind !== "leave");
    const inner = (when: string): Around => ({ ...around, when: [...around.when, when] });
    if (!seen(item.no)) return this.of(item.yes, inner(sayWhen(item.caption)), inStage);
    if (!seen(item.yes)) return this.of(item.no, inner(sayWhen("")), inStage);
    return [
      { kind: "choice", id: `${item.id}:yes`, says: item.caption ? withoutStop(item.caption) : "In some cases" },
      ...this.of(item.yes, around, inStage),
      { kind: "choice", id: `${item.id}:no`, says: "Otherwise" },
      ...this.of(item.no, around, inStage),
    ];
  }

  /** A way to start that does nothing here is left out, and the only one needs no heading. */
  private start(item: Extract<Item, { kind: "start" }>, around: Around): Line[] {
    const lines = this.of(item.items, around, false);
    if (lines.length === 0) return [];
    return this.starts > 1 ? [{ kind: "start", id: item.id, says: sayStart(item.text) }, ...lines] : lines;
  }

  /** A repetition or a function: a group of its own, or its steps in place. */
  private boxed(item: Boxed, around: Around, inStage: boolean): Line[] {
    if (this.isStage(item, inStage)) return [this.stage(item, around)];
    return this.of(item.items, item.kind === "loop" ? { ...around, loops: [...around.loops, sayLoop(item)] } : around, inStage);
  }

  private one(item: Item, around: Around, inStage: boolean): Line[] {
    switch (item.kind) {
      case "step": return [{ kind: "step", id: item.id, item, says: saysOf(item, this.names), ...inOutOf(item, this.graph, this.words), ...around }];
      case "if": return this.choice(item, around, inStage);
      case "loop":
      case "function": return this.boxed(item, around, inStage);
      case "stop": return [{ kind: "stop", id: item.id, says: sayStop(item.caption), ...around }];
      case "return": return [{ kind: "return", id: item.id, says: sayEnd(item.caption), ...around }];
      case "start": return this.start(item, around);
      default: return [];
    }
  }

  of(items: Item[], around: Around, inStage: boolean): Line[] {
    return items.flatMap((item) => this.one(item, around, inStage));
  }
}

/** The lines of the drawing, from the first step to the last. */
export function linesOf(tree: Item[], graph: Pick<FlowGraph, "nodes" | "edges">, names: Names): Line[] {
  const all = stepsIn(tree).length;
  const starts = tree.filter((x) => x.kind === "start" && stepsIn(x.items).length > 0).length;
  return new Lines(graph, names, all > LONG, all, starts).of(tree, BLANK, false);
}

export const stagesOf = (lines: Line[]): Stage[] => lines.filter((l): l is Stage => l.kind === "stage");
export const isIn = ({ lines }: Stage, id: string | undefined): boolean => lines.some((l) => l.id === id);

/** The step or the end that a place in the code is, if it is one. A run can also fail between the steps. */
export const lineAt = (tree: Item[], id: string | undefined): string | undefined => flat(tree).find((x) => x.id === id && !("items" in x) && x.kind !== "if")?.id;
