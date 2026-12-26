// The arguments of a tool, read from its JSON Schema: what the Overview says
// about them, and what the form of Try it is made of (#3442, #3443).

export type ArgKind = "text" | "whole" | "number" | "yesno" | "object" | "list" | "any";

export interface Arg {
  name: string;
  kind: ArgKind;
  needed: boolean;
  about: string;
  /** What the tool takes when it is left out. */
  fallback?: unknown;
  choices?: string[];
  /** The arguments inside an object. Empty when the schema does not say them. */
  fields?: Arg[];
  /** What a list is made of. */
  item?: Arg;
  format?: string;
  min?: number;
  max?: number;
  minLength?: number;
  maxLength?: number;
  pattern?: string;
  /** The platform adds it, and the tool does not get it. */
  own?: boolean;
}

type Schema = Record<string, unknown>;

const isObject = (v: unknown): v is Schema => typeof v === "object" && v !== null && !Array.isArray(v);
const numberOf = (v: unknown) => (typeof v === "number" ? v : undefined);
const textOf = (v: unknown) => (typeof v === "string" ? v : undefined);

const KINDS: Record<string, ArgKind> = { string: "text", integer: "whole", number: "number", boolean: "yesno", object: "object", array: "list" };

const DEEPEST = 6;

/** Follows a reference, and takes the one shape of "this or nothing". */
function plain(schema: unknown, root: Schema): Schema {
  if (!isObject(schema)) return {};
  const ref = textOf(schema.$ref);
  if (ref?.startsWith("#/")) {
    const found = ref.slice(2).split("/").reduce<unknown>((at, key) => (isObject(at) ? at[key] : undefined), root);
    return { ...plain(found, root), ...without(schema, "$ref") };
  }
  const several = [schema.anyOf, schema.oneOf].find(Array.isArray) as unknown[] | undefined;
  const real = several?.filter((s) => !(isObject(s) && s.type === "null"));
  if (real?.length === 1) return { ...plain(real[0], root), ...without(without(schema, "anyOf"), "oneOf") };
  return schema;
}

const without = (schema: Schema, key: string): Schema => Object.fromEntries(Object.entries(schema).filter(([k]) => k !== key));

function kindOf(schema: Schema): ArgKind {
  const type = Array.isArray(schema.type) ? schema.type.filter((t) => t !== "null") : [schema.type];
  if (type.length === 1 && typeof type[0] === "string") return KINDS[type[0]] ?? "any";
  if (isObject(schema.properties)) return "object";
  return Array.isArray(schema.enum) ? "text" : "any";
}

function argOf(name: string, given: unknown, needed: boolean, root: Schema, depth: number): Arg {
  const s = plain(given, root);
  const kind = kindOf(s);
  const inside = depth < DEEPEST;
  return {
    name, kind, needed,
    about: textOf(s.description) ?? "",
    fallback: s.default,
    choices: Array.isArray(s.enum) ? s.enum.filter((v) => v !== null).map(String) : undefined,
    fields: kind === "object" ? (inside ? fieldsOf(s, root, depth + 1) : []) : undefined,
    item: kind === "list" ? argOf("", inside ? s.items : undefined, true, root, depth + 1) : undefined,
    format: textOf(s.format),
    min: numberOf(s.minimum),
    max: numberOf(s.maximum),
    minLength: numberOf(s.minLength),
    maxLength: numberOf(s.maxLength),
    pattern: textOf(s.pattern),
  };
}

function fieldsOf(schema: Schema, root: Schema, depth: number): Arg[] {
  const needed = Array.isArray(schema.required) ? schema.required : [];
  const all = isObject(schema.properties) ? Object.entries(schema.properties) : [];
  return all.map(([name, s]) => argOf(name, s, needed.includes(name), root, depth));
}

const OWN: Record<string, string> = {
  session_id: "The session ID of the assistant, returned by platform_info.",
  purpose: "One sentence that describes the task and the reason for this call.",
};

/** The arguments of a tool, those the platform adds last. */
export function argsOf(schema: unknown, added: string[] = []): Arg[] {
  const root = isObject(schema) ? schema : {};
  const own = added.map((name): Arg => ({ name, kind: "text", needed: true, about: OWN[name] ?? "", own: true }));
  return [...fieldsOf(plain(root, root), root, 0).filter((a) => !added.includes(a.name)), ...own];
}

const MANY: Record<ArgKind, string> = { text: "text", whole: "whole numbers", number: "numbers", yesno: "yes or no", object: "objects", list: "lists", any: "values of any type" };
const ONE: Record<ArgKind, string> = { text: "Text", whole: "Whole number", number: "Number", yesno: "Yes or no", object: "Object", list: "List", any: "Any value" };
const FORMATS: Record<string, string> = { date: "Date", "date-time": "Date and time", time: "Time", email: "Email address", uri: "URL" };

export function sayKind({ kind, format, item }: Arg): string {
  if (kind === "text") return FORMATS[format ?? ""] ?? ONE.text;
  return kind === "list" && item && item.kind !== "any" ? `List of ${MANY[item.kind]}` : ONE[kind];
}

export function sayValue(value: unknown): string {
  if (typeof value === "boolean") return value ? "yes" : "no";
  return typeof value === "string" ? value : JSON.stringify(value);
}

/** An argument, and how deep it lies in others. */
export interface ArgRow {
  arg: Arg;
  depth: number;
  /** "customer.address.city" */
  path: string;
}

/** Every argument with those inside it, in the order they are read. */
export const rowsOf = (args: Arg[], depth = 0, before = ""): ArgRow[] =>
  args.flatMap((arg) => {
    const path = `${before}${arg.name}`;
    return [{ arg, depth, path }, ...rowsOf(arg.fields ?? arg.item?.fields ?? [], depth + 1, `${path}.`)];
  });
