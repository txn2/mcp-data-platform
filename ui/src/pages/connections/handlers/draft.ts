import { inputOf, type CallChoice, type CallCondition, type CallHandlerKind, type ConnectionHandler, type HandlerInput, type ScriptParam } from "@/api/admin/hooks/connectionHandlers";
import { textOf, type Row } from "@/lib/rows";

// What the form of a handler holds (#3463), and how it is sent.

export const PERSONA = "persona:";

export interface HandlerDraft {
  automation: string | null;
  only: "all" | "some";
  operations: string[];
  /** Field and value, or place, name and value where the fields are not known. */
  conditions: Row[];
  who: "" | "all" | "some";
  /** Addresses, and personas as `persona:support`. */
  people: string[];
  counted: string;
  plan: "each" | "plan";
  margin: number | null;
  seconds: number | null;
  onFailure: string;
  protect: string[];
  args: Record<string, string>;
  approve: boolean;
}

const PLACES: CallCondition["in"][] = ["path", "body", "query"];
const row = (c: CallCondition, i: number): Row => ({ id: `kept-${i}`, cells: { field: `${c.in}.${c.name}`, in: c.in, name: c.name, equals: c.equals } });

const FAILS: Record<CallHandlerKind, string> = { policy: "hold", transform: "fail", watch: "" };

const text = (value: unknown): string => (typeof value === "string" ? value : JSON.stringify(value));

/** The people that a handler names, as the form holds them. */
const peopleOf = ({ personas, users }: HandlerInput) => [...personas.map((p) => `${PERSONA}${p}`), ...users];

export function draftOf(kind: CallHandlerKind, h?: ConnectionHandler): HandlerDraft {
  if (!h) return { automation: null, only: "all", operations: [], conditions: [], who: "", people: [], counted: "", plan: "each", margin: 0, seconds: 2, onFailure: FAILS[kind], protect: [], args: {}, approve: true };
  const now = inputOf(h);
  const people = peopleOf(now);
  return {
    automation: h.script_id,
    only: now.operations.length ? "some" : "all", operations: now.operations,
    conditions: now.conditions.map(row),
    who: people.length ? "some" : "all", people,
    counted: now.items_path ?? "", plan: now.plan ? "plan" : "each", margin: now.plan_margin ?? 0,
    seconds: h.timeout_ms / 1000, onFailure: h.on_failure, protect: now.protected ?? [],
    args: Object.fromEntries(Object.entries(now.args).map(([k, v]) => [k, text(v)])),
    approve: false,
  };
}

/** A condition as it is sent. The name may have points of its own. */
export function conditionOf(r: Row): CallCondition | null {
  const field = textOf(r, "field");
  const at = field.indexOf(".");
  const [place, name] = field ? [field.slice(0, at), field.slice(at + 1)] : [textOf(r, "in"), textOf(r, "name")];
  const known = PLACES.find((p) => p === place);
  return known && name ? { in: known, name, equals: textOf(r, "equals") } : null;
}

const conditionsOf = (d: HandlerDraft) => d.conditions.map(conditionOf).filter((c): c is CallCondition => c !== null);

/** Which calls it works on. */
export const choiceOf = (d: HandlerDraft): CallChoice => ({
  operations: d.only === "some" ? d.operations : [],
  personas: d.who === "some" ? d.people.filter((p) => p.startsWith(PERSONA)).map((p) => p.slice(PERSONA.length)) : [],
  users: d.who === "some" ? d.people.filter((p) => !p.startsWith(PERSONA)) : [],
  conditions: conditionsOf(d),
});

/** What still has to be chosen before it can be said what it does. */
export const missingIn = (d: HandlerDraft): string[] => [
  !d.automation && "the automation",
  d.only === "some" && d.operations.length === 0 && "the operations",
  (!d.who || (d.who === "some" && d.people.length === 0)) && "the people",
].filter((m): m is string => Boolean(m));

const READ: Record<string, (raw: string) => unknown> = { int: Number, integer: Number, float: Number, number: Number, bool: (raw) => raw === "true", boolean: (raw) => raw === "true" };

export const isList = (type: string): boolean => type.startsWith("list") || type === "array";

/** A list is typed as JSON, or with commas. */
export function readList(raw: string): unknown[] | null {
  if (!raw.trim().startsWith("[")) return raw.split(",").map((x) => x.trim()).filter(Boolean);
  try {
    const value: unknown = JSON.parse(raw);
    return Array.isArray(value) ? value : null;
  } catch {
    return null;
  }
}

/** The values for the code, each as the kind of value it is. */
export function argsOf(typed: Record<string, string>, params: ScriptParam[]): Record<string, unknown> {
  return Object.fromEntries(Object.entries(typed).filter(([, raw]) => raw !== "").map(([name, raw]) => {
    const type = params.find((p) => p.name === name)?.type ?? "";
    if (isList(type)) return [name, readList(raw)];
    return [name, READ[type]?.(raw) ?? raw];
  }));
}

export function sentOf(kind: CallHandlerKind, connection: string, d: HandlerDraft, params: ScriptParam[]): HandlerInput {
  const choice = choiceOf(d);
  return {
    kind, connection, ...choice, everyone: d.who === "all",
    args: argsOf(d.args, params), approve: d.approve,
    ...(kind !== "watch" && { timeout_ms: Math.round((d.seconds ?? 2) * 1000), on_failure: d.onFailure }),
    ...(kind === "policy" && { items_path: d.counted, plan: d.plan === "plan", plan_margin: d.plan === "plan" ? (d.margin ?? 0) : 0 }),
    ...(kind === "transform" && { protected: d.protect }),
  };
}

/** Approves the version that the form offers, never one that it did not show. */
export const approvalOf = (d: HandlerDraft, offered: number | null): Pick<HandlerInput, "approve" | "version"> =>
  (d.approve && offered !== null ? { approve: true, version: offered } : { approve: false });
