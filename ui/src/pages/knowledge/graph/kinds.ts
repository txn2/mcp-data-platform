import type { HowLinked } from "@/api/portal/hooks/knowledgeWeb";
import { KINDS, OTHER } from "../parts/refKinds";

// How each type of item looks and what its links are called. The color says
// which family it is of, the shape and the fill which type in the family.

export type Shape = "circle" | "square" | "diamond" | "triangle";
export interface Mark { family: 0 | 1 | 2 | 3; shape: Shape; full: boolean }

const MARKS: Record<string, Mark> = {
  knowledge_page: { family: 0, shape: "circle", full: true },
  glossary_term: { family: 0, shape: "circle", full: false },
  glossary_node: { family: 0, shape: "triangle", full: false },
  tag: { family: 0, shape: "diamond", full: false },
  domain: { family: 0, shape: "diamond", full: true },
  data_product: { family: 0, shape: "triangle", full: true },
  dataset: { family: 1, shape: "square", full: true },
  resource: { family: 1, shape: "square", full: false },
  column: { family: 1, shape: "diamond", full: false },
  connection: { family: 1, shape: "diamond", full: true },
  schema_document: { family: 1, shape: "triangle", full: false },
  script: { family: 2, shape: "circle", full: true },
  prompt: { family: 2, shape: "circle", full: false },
  asset: { family: 3, shape: "circle", full: true },
  collection: { family: 3, shape: "circle", full: false },
};
const OTHER_MARK: Mark = { family: 1, shape: "triangle", full: true };

export const markOf = (kind: string): Mark => MARKS[kind] ?? OTHER_MARK;
export const wordsOf = (kind: string) => KINDS[kind] ?? OTHER;

/** The types in the order of the legend. */
const ORDER = Object.keys(MARKS);
export const kindOrder = (kind: string) => (ORDER.indexOf(kind) + ORDER.length + 1) % (ORDER.length + 1);

/** Muted, and apart from each other also for color-blind readers: knowledge, data, automations, assets. */
export const FAMILIES = {
  light: ["#2e64a6", "#a67628", "#863868", "#008971"],
  dark: ["#4a7cbb", "#c0924e", "#a25883", "#4ab098"],
};

/** The outline of a mark, `r` from its middle. */
export function outline(shape: Shape, x: number, y: number, r: number): string {
  if (shape === "square") return `M${x - r * 0.86},${y - r * 0.86}h${r * 1.72}v${r * 1.72}h${-r * 1.72}Z`;
  if (shape === "diamond") return `M${x},${y - r * 1.2}L${x + r * 1.2},${y}L${x},${y + r * 1.2}L${x - r * 1.2},${y}Z`;
  if (shape === "triangle") return `M${x},${y - r * 1.15}L${x + r * 1.1},${y + r * 0.85}H${x - r * 1.1}Z`;
  return `M${x - r},${y}a${r},${r} 0 1,0 ${2 * r},0a${r},${r} 0 1,0 ${-2 * r},0Z`;
}

/** A kind of link in the words of a list and of a sentence, seen from each end. */
interface LinkWords { list: [from: string, to: string]; say: [from: string, to: string] }

const MENTIONS: LinkWords = { list: ["Mentions", "Mentioned in"], say: ["mentions", "is mentioned in"] };
const LINKS: Record<HowLinked, LinkWords> = {
  reads: { list: ["Reads", "Read by"], say: ["reads", "is read by"] },
  makes: { list: ["Creates", "Created by"], say: ["creates", "is created by"] },
  made_from: { list: ["Built from", "Used to build"], say: ["is built from", "is used to build"] },
  uses: { list: ["Uses", "Used by"], say: ["uses", "is used by"] },
  contains: { list: ["Contains", "In collection"], say: ["contains", "is in"] },
  text: MENTIONS,
  hand: MENTIONS,
  insight: MENTIONS,
};

/** The ways two items are linked, each once. */
export const linkWords = (how: HowLinked[]): LinkWords[] => [...new Set(how.map((h) => LINKS[h] ?? MENTIONS))];
