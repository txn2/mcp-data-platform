import type { Arg } from "../args";

// What is typed into the form of Try it, and the values it stands for (#3443).

export type Draft = string | number | null | string[] | DraftValues | DraftValues[];
export type DraftValues = { [name: string]: Draft };

export type Widget = "sql" | "text" | "choice" | "yesno" | "number" | "entries" | "group" | "groups" | "json";

type Values = Record<string, unknown>;

export const isValues = (v: unknown): v is Values => typeof v === "object" && v !== null && !Array.isArray(v);

const SINGLE: Record<string, Widget> = { text: "text", whole: "number", number: "number", yesno: "yesno", any: "json" };
const ENTRIES = new Set(["text", "whole", "number"]);

function widgetOfList(item?: Arg): Widget {
  if (item?.kind === "object" && item.fields?.length) return "groups";
  return item && ENTRIES.has(item.kind) ? "entries" : "json";
}

/** What an argument is filled in with. */
export function widgetOf({ name, kind, choices, fields, item }: Arg): Widget {
  if (kind === "object") return fields?.length ? "group" : "json";
  if (kind === "list") return widgetOfList(item);
  if (choices) return "choice";
  return name === "sql" && kind === "text" ? "sql" : SINGLE[kind]!;
}

const isNumber = ({ kind }: Pick<Arg, "kind">) => kind === "whole" || kind === "number";
const asText = (v: unknown) => (typeof v === "string" ? v : JSON.stringify(v));
const some = (values: Values) => (Object.keys(values).length ? values : undefined);
const orNone = <T,>(list: T[]) => (list.length ? list : undefined);

/** A value written as JSON, or as the text it is. */
export function readAny(text: string): unknown {
  try {
    return JSON.parse(text) as unknown;
  } catch {
    return text;
  }
}

/** How one kind of field holds a value of the tool. */
interface Codec {
  blank: (arg: Arg) => Draft;
  /** The field's own value for one of the tool's. */
  read: (arg: Arg, value: unknown) => Draft;
  /** The tool's value for what is typed, undefined where nothing is. */
  write: (arg: Arg, draft: Draft) => unknown;
}

const TEXT: Codec = {
  blank: () => "",
  read: (_arg, v) => asText(v),
  write: (arg, d) => {
    const text = String(d);
    if (!text.trim()) return undefined;
    return isNumber(arg) ? Number(text) : text;
  },
};

const CODECS: Record<Widget, Codec> = {
  sql: TEXT,
  text: TEXT,
  choice: TEXT,
  number: { blank: () => null, read: (_arg, v) => (typeof v === "number" ? v : null), write: (_arg, d) => d ?? undefined },
  yesno: { blank: () => "", read: (_arg, v) => (v === true ? "yes" : "no"), write: (_arg, d) => (d ? d === "yes" : undefined) },
  json: { blank: () => "", read: (_arg, v) => (typeof v === "string" ? v : JSON.stringify(v, null, 2)), write: (_arg, d) => (String(d).trim() ? readAny(String(d)) : undefined) },
  entries: {
    blank: () => [],
    read: (_arg, v) => (Array.isArray(v) ? v : [v]).map(asText),
    write: (arg, d) => orNone((d as string[]).map((t) => (isNumber(arg.item!) ? Number(t) : t))),
  },
  group: { blank: () => ({}), read: (arg, v) => draftsOf(arg.fields!, v), write: (arg, d) => some(valuesOf(arg.fields!, d as DraftValues)) },
  groups: {
    // One that has to be there is open from the start.
    blank: (arg) => (arg.needed ? [{}] : []),
    read: (arg, v) => (Array.isArray(v) ? v.map((one) => draftsOf(arg.item!.fields!, one)) : []),
    write: (arg, d) => orNone((d as DraftValues[]).map((one) => valuesOf(arg.item!.fields!, one)).filter(some)),
  },
};

export function draftOf(arg: Arg, value: unknown): Draft {
  const codec = CODECS[widgetOf(arg)];
  return value === undefined || value === null ? codec.blank(arg) : codec.read(arg, value);
}

export const draftsOf = (args: Arg[], values: unknown): DraftValues =>
  Object.fromEntries(args.map((a) => [a.name, draftOf(a, isValues(values) ? values[a.name] : undefined)]));

const valueOf = (arg: Arg, draft: Draft | undefined): unknown => (draft === undefined ? undefined : CODECS[widgetOf(arg)].write(arg, draft));

/** What is sent: only what was filled in. */
export const valuesOf = (args: Arg[], drafts: DraftValues | undefined): Values =>
  Object.fromEntries(args.map((a) => [a.name, valueOf(a, drafts?.[a.name])]).filter(([, v]) => v !== undefined));

export const isFilled = (arg: Arg, draft: Draft | undefined) => valueOf(arg, draft) !== undefined;
