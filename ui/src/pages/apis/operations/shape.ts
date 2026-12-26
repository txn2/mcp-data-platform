import type { Schema, Shapes } from "@/api/apis/operations";

// How the shape of data is said: kinds as words, groups that open one by one,
// and the smallest example of what has to be sent (#3425).

const REF = "#/shapes/";

export const nameOfRef = (schema?: Schema): string | undefined => (schema?.$ref?.startsWith(REF) ? schema.$ref.slice(REF.length) : undefined);

/** All parts of a shape that is made of several, as one. */
function joined(schema: Schema, shapes: Shapes, seen: ReadonlySet<string>): Schema {
  const { allOf, ...own } = schema;
  if (!allOf) return own;
  return [...allOf.map((s) => follow(s, shapes, seen).schema), own].reduce((all, s) => ({
    ...all,
    ...s,
    properties: { ...all.properties, ...s.properties },
    required: [...new Set([...(all.required ?? []), ...(s.required ?? [])])],
  }), {});
}

function follow(schema: Schema, shapes: Shapes, seen: ReadonlySet<string>): { schema: Schema; missing?: string } {
  const name = nameOfRef(schema);
  if (name === undefined) return { schema: joined(schema, shapes, seen) };
  if (seen.has(name)) return { schema: {} };
  const named = shapes[name];
  if (!named) return { schema: {}, missing: name };
  return follow(named, shapes, new Set([...seen, name]));
}

/** The shape behind a schema, or the name of the one that still has to be read. */
export const shapeOf = (schema: Schema | undefined, shapes: Shapes) => follow(schema ?? {}, shapes, new Set());

const typeOf = ({ type }: Schema): string => (Array.isArray(type) ? type.find((t) => t !== "null") : type) ?? "";

const WORDS: Record<string, string> = { string: "Text", integer: "Whole number", number: "Number", boolean: "Yes or no", object: "Object", array: "List" };
const FORMATS: Record<string, string> = { date: "Date", "date-time": "Date and time", binary: "File" };
const LISTS: Record<string, string> = { Text: "List of texts", "Whole number": "List of whole numbers", Number: "List of numbers", Date: "List of dates", Object: "List of objects" };

/** A field that holds fields of its own, by name or by any name. */
const isGroup = (s: Schema) => typeOf(s) === "object" || s.properties !== undefined || s.additionalProperties !== undefined;
const waysOf = (s: Schema): Schema[] | undefined => s.oneOf ?? s.anyOf;

/** What kind of value it is, in a word or two. */
export function kindOf(schema: Schema | undefined, shapes: Shapes): string {
  const { schema: s, missing } = shapeOf(schema, shapes);
  if (missing || isGroup(s)) return "Object";
  if (typeOf(s) === "array" || s.items) return LISTS[kindOf(s.items, shapes)] ?? "List";
  return waysOf(s) ? "One of several types" : plainKind(s);
}

const plainKind = (s: Schema) => FORMATS[s.format ?? ""] ?? WORDS[typeOf(s)] ?? (s.enum ? "Text" : "Any value");

export interface FieldRow {
  /** Its place in the tree, which says which groups are open. */
  key: string;
  name: string;
  kind: string;
  level: number;
  needed: boolean;
  description?: string;
  choices?: string[];
  /** It holds more: open or closed. */
  open?: boolean;
  /** The shape to read before it can open. */
  missing?: string;
}

interface Inner {
  name: string;
  schema: Schema;
  needed: boolean;
  description?: string;
}

const byNeed = (a: Inner, b: Inner) => Number(b.needed) - Number(a.needed);

/** The fields a value holds, those that are needed first. */
export function fieldsOf(schema: Schema | undefined, shapes: Shapes): Inner[] {
  const { schema: s } = shapeOf(schema, shapes);
  if (s.items) return fieldsOf(s.items, shapes);
  const named = Object.entries(s.properties ?? {}).map(([name, inner]) => ({ name, schema: inner, needed: s.required?.includes(name) ?? false }));
  const any = s.additionalProperties ? [{ name: "any name", schema: s.additionalProperties, needed: false }] : [];
  const ways = (waysOf(s) ?? []).map((way, i) => ({ name: nameOfRef(way) ?? way.title ?? `type ${i + 1}`, schema: way, needed: false }));
  return [...named.sort(byNeed), ...any, ...ways];
}

/** The shape that is missing under a list or by itself. */
function missingIn(schema: Schema, shapes: Shapes): string | undefined {
  const { schema: s, missing } = shapeOf(schema, shapes);
  return missing ?? (s.items ? missingIn(s.items, shapes) : undefined);
}

function choicesOf(schema: Schema, shapes: Shapes): string[] | undefined {
  const { schema: s } = shapeOf(schema, shapes);
  return (s.enum ?? (s.items && choicesOf(s.items, shapes)))?.map(String);
}

function rowOf({ name, schema, needed, description }: Inner, key: string, level: number, open: ReadonlySet<string>, shapes: Shapes): FieldRow {
  const missing = missingIn(schema, shapes);
  const holds = missing !== undefined || fieldsOf(schema, shapes).length > 0;
  return {
    key, name, level, needed, missing,
    kind: kindOf(schema, shapes),
    description: description || schema.description || shapeOf(schema, shapes).schema.description,
    choices: choicesOf(schema, shapes),
    open: holds ? open.has(key) && missing === undefined : undefined,
  };
}

/** The rows of a shape, as far as its groups are open. */
export function rowsOf(fields: Inner[], shapes: Shapes, open: ReadonlySet<string>, under = "", level = 0): FieldRow[] {
  return fields.flatMap((f) => {
    const row = rowOf(f, `${under}/${f.name}`, level, open, shapes);
    return row.open ? [row, ...rowsOf(fieldsOf(f.schema, shapes), shapes, open, row.key, level + 1)] : [row];
  });
}

const DEEP = 8;

/** "<whole number>": what has to be put in its place. */
const placeholder = (kind: string) => `<${kind.toLowerCase()}>`;

/** The smallest value the shape allows: what is needed, and everything where it does not say. */
export function sampleOf(schema: Schema | undefined, shapes: Shapes, depth = 0): unknown {
  const { schema: s } = shapeOf(schema, shapes);
  if (s.enum?.length) return s.enum[0];
  if (s.items) return depth > DEEP ? [] : [sampleOf(s.items, shapes, depth + 1)];
  if (s.properties) return sampleGroup(s, shapes, depth);
  const ways = waysOf(s);
  if (ways && depth <= DEEP) return sampleOf(ways[0], shapes, depth + 1);
  return sampleOne(s, shapes);
}

function sampleGroup(s: Schema, shapes: Shapes, depth: number) {
  if (depth > DEEP) return {};
  const names = s.required?.length ? s.required : Object.keys(s.properties!);
  return Object.fromEntries(names.filter((n) => s.properties![n]).map((n) => [n, sampleOf(s.properties![n], shapes, depth + 1)]));
}

const PLAIN: Record<string, unknown> = { integer: 0, number: 0, boolean: false, object: {}, array: [] };

function sampleOne(s: Schema, shapes: Shapes): unknown {
  const type = typeOf(s);
  return type in PLAIN ? PLAIN[type] : placeholder(kindOf(s, shapes));
}

const refsIn = (value: unknown): string[] => [...JSON.stringify(value ?? null).matchAll(/"\$ref":"#\/shapes\/((?:[^"\\]|\\.)*)"/g)].map((m) => JSON.parse(`"${m[1]}"`) as string);

/** The schema as text, with every shape it needs, as programs read it. */
export function schemaText(schema: Schema, shapes: Shapes): string {
  const used: Shapes = {};
  const waits = refsIn(schema);
  while (waits.length > 0) {
    const name = waits.pop()!;
    if (used[name] || !shapes[name]) continue;
    used[name] = shapes[name];
    waits.push(...refsIn(shapes[name]));
  }
  const whole = Object.keys(used).length > 0 ? { ...schema, $defs: used } : schema;
  return JSON.stringify(whole, null, 2).replace(/"\$ref": "#\/shapes\//g, '"$ref": "#/$defs/');
}
