import { File, History, KeyRound, MessageSquare, Plug, Table2, type LucideIcon } from "lucide-react";

import type { FlowGraph, FlowStep, StepWords } from "@/api/automations/flow";
import type { StepItem } from "./tree";

// What a step reads, writes and sends, as things a person knows: tables, files,
// connections, messages.

export interface Thing {
  icon: LucideIcon;
  name: string;
  /** What kind of thing it is, and where. */
  note: string;
}

export interface InOut {
  reads: Thing[];
  writes: Thing[];
}

const NOTHING: InOut = { reads: [], writes: [] };
/** Words of a card that stand for tables only known while the automation runs. */
const NO_TABLE = /at run time|^\+ |^no statement|^statements|^batch of|^read$|…$/;
const CODE = /\{[^{}]*\}/g;

/** A name without the code that makes a part of it. */
const plain = (text: string) => text.replace(CODE, "…");
const isKnown = (name: string) => name !== "" && name !== "…";

const table = (name: string, on: string | undefined): Thing => ({ icon: Table2, name: plain(name), note: on ? `Table in ${on}` : "Table" });
const connection = (name: string): Thing => ({ icon: Plug, name, note: "Connection" });
const only = (thing: Thing, way: keyof InOut): InOut => ({ ...NOTHING, [way]: isKnown(thing.name) ? [thing] : [] });

const VERB = /^(?:read|insert(?: into)?|delete(?: from)?|update|merge(?: into)?|upsert(?: into)?|copy|truncate|create|drop|alter|writes)\s+/i;
/** "insert into orders, order_lines" */
const tablesOf = (line: string) => (NO_TABLE.test(line) ? [] : line.replace(VERB, "").split(/,\s*/)).filter((name) => isKnown(plain(name)));
const isRead = (line: string) => /^read\b/i.test(line);

/** The statements of a step, as its card has them. */
function statementsOf({ kind, detail, subtitle }: FlowStep): string[] {
  if (kind !== "write" && detail?.length) return detail;
  return kind !== "transaction" && subtitle ? [subtitle] : [];
}

/** A connection that the step only reads from, or writes to. */
const byRole = (step: FlowStep, name: string) => only(connection(name), step.role === "reads" ? "reads" : "writes");

function ofData(step: FlowStep, on: string | undefined): InOut {
  const lines = statementsOf(step);
  const reading = (line: string) => step.kind === "query" || isRead(line);
  const found = (read: boolean) => lines.filter((line) => reading(line) === read).flatMap(tablesOf).map((name) => table(name, on));
  const all: InOut = { reads: found(true), writes: found(false) };
  return all.reads.length + all.writes.length > 0 || !on ? all : byRole(step, on);
}

const MESSAGE = /^(Notify|Post to|Send to) /;

function ofMessage(step: FlowStep): InOut {
  const verb = MESSAGE.exec(step.title)?.[1];
  const name = plain(step.title.replace(MESSAGE, ""));
  const people = verb === "Send to" || name.includes("@");
  return only({ icon: MessageSquare, name: isKnown(name) ? name : "A message", note: people ? "Message to people" : "Message to a channel" }, "writes");
}

const file = (name: string, note: string): Thing => ({ icon: File, name: isKnown(plain(name)) ? plain(name) : "A file", note });

/** Calls that use a stored secret, and whether they change it. */
const SECRETS: Record<string, keyof InOut> = { "Store secret": "writes", "Delete secret": "writes", "Secret stored?": "reads" };

function ofTool(step: FlowStep, words: StepWords): InOut {
  const kept = SECRETS[step.title];
  if (kept) return only({ icon: KeyRound, name: plain(step.subtitle ?? ""), note: "Secret" }, kept);
  if (step.title === "Read resource" || step.title === "Scan file") return only(file(step.subtitle ?? "", "File in Resources"), "reads");
  return words.connection ? byRole(step, words.connection) : NOTHING;
}

type Reader = (step: FlowStep, words: StepWords) => InOut;

const onOf = (words: StepWords) => words.connection ?? (words.on === "default connection" ? "the default connection" : undefined);
const data: Reader = (step, words) => ofData(step, onOf(words));
const message: Reader = (step) => ofMessage(step);
const saves = (thing: (name: string, words: StepWords) => Thing): Reader => (step, words) => only(thing(step.subtitle ?? "", words), "writes");

const BY_KIND: Record<string, Reader> = {
  query: data,
  write: data,
  transaction: data,
  notify: message,
  publish: message,
  export: saves((name, words) => file(name, words.on ?? "File")),
  publish_data: saves((name) => file(name, "Data of an asset")),
  table: saves((name, words) => table(name, onOf(words))),
  save_state: saves(() => ({ icon: History, name: "Values for the next run", note: "Memory of this automation" })),
};

const ofStep: Reader = (step, words) => (BY_KIND[step.kind] ?? ofTool)(step, words);

const MEMORY: Thing = { icon: History, name: "Values of the last run", note: "Memory of this automation" };

/** Whether the step is given what the last run saved. */
const usesMemory = ({ nodes, edges }: Pick<FlowGraph, "nodes" | "edges">, step: string) => edges.some((e) => e.to === step && nodes.some((n) => n.id === e.from && n.kind === "state"));

export const distinct = (things: Thing[]): Thing[] => [...new Map(things.map((t) => [`${t.note}/${t.name}`, t])).values()];

/** What a step reads and what it writes or sends. */
export function inOutOf(item: StepItem, graph: Pick<FlowGraph, "nodes" | "edges">, wordsOf: (step: FlowStep) => StepWords): InOut {
  const all = [item.step, ...item.also].map((step) => ofStep(step, wordsOf(step)));
  const memory = usesMemory(graph, item.id) ? [MEMORY] : [];
  return { reads: distinct([...all.flatMap((x) => x.reads), ...memory]), writes: distinct(all.flatMap((x) => x.writes)) };
}
