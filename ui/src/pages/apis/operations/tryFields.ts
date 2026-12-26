import type { OperationDetail, Parameter, Schema, Shapes } from "@/api/apis/operations";
import type { Picked } from "@/lib/upload";
import { bodyOf, isBlank, isSecretName, PLACES, readObject, variablesOf, withoutSecrets } from "./request";
import { fieldsOf, kindOf, shapeOf } from "./shape";
import type { Given } from "./use";

// The form of "Try it" (#3425): a field for each value, those that are needed
// first, and the body as text. What was typed is text until it is sent.

export interface TryField {
  /** Its name, and where it goes. */
  id: string;
  name: string;
  place: Parameter["in"];
  kind: string;
  required: boolean;
  secret: boolean;
  description?: string;
  choices?: string[];
  schema?: Schema;
}

export type Typed = Record<string, string>;
export const BODY = "body";
export const VARIABLES = "variables";

const fieldOf = (place: Parameter["in"], { name, needed: required, schema, description }: { name: string; needed: boolean; schema?: Schema; description?: string }, shapes: Shapes): TryField => {
  const kind = kindOf(schema, shapes);
  const own = shapeOf(schema, shapes).schema;
  return { id: `${place}:${name}`, name, place, required, kind, schema, secret: isSecretName(name), description: description || own.description, choices: kind === "Yes or no" ? ["true", "false"] : own.enum?.map(String) };
};

export function tryFieldsOf({ kind, parameters, body, shapes }: OperationDetail): TryField[] {
  if (kind === "graphql") return [];
  const sent = parameters.filter((p) => PLACES[p.in]).map((p) => fieldOf(p.in, { ...p, needed: p.required ?? false }, shapes));
  const form = body?.as === "form" ? fieldsOf(body.schema, shapes).map((f) => fieldOf("form", f, shapes)) : [];
  return [...sent, ...form].sort((a, b) => Number(b.required) - Number(a.required));
}

/** Whether the body is written as text in one box. */
export const writesBody = ({ kind, body }: OperationDetail): boolean => kind !== "graphql" && body !== undefined && (body.as === "json" || body.as === "text");

const text = (value: unknown): string => {
  if (isBlank(value)) return "";
  if (Array.isArray(value)) return value.join(", ");
  return typeof value === "object" ? JSON.stringify(value) : String(value);
};

const pretty = (value: unknown) => (value === undefined ? "{}" : JSON.stringify(withoutSecrets(value), null, 2));

/** What the form starts with: the values of the last call or of a saved one, and an example of the body. */
export function startOf(op: OperationDetail, given?: Given): Typed {
  const start: Typed = {};
  for (const f of tryFieldsOf(op)) start[f.id] = f.secret ? "" : text(before(f, given)?.[f.name]);
  if (op.kind === "graphql") start[VARIABLES] = pretty(variablesOf(op, given));
  if (writesBody(op)) start[BODY] = op.body!.as === "text" ? text(given?.body) : pretty(bodyOf(op, given));
  return start;
}

/** The values from before that go to the same place. */
const before = ({ place }: TryField, given?: Given) => (place === "form" ? given?.body : given?.[PLACES[place]!]) as Record<string, unknown> | undefined;

function valueOf({ kind }: TryField, typed: string): unknown {
  if (kind === "Whole number" || kind === "Number") return Number(typed);
  if (kind === "Yes or no") return typed === "true";
  if (kind.startsWith("List")) return typed.split(",").map((t) => t.trim()).filter(Boolean);
  if (kind === "Object") return readObject(typed) ?? typed;
  return typed;
}

/** What is wrong with a text that has to be JSON, or "". */
export function checkJson(value: string, object = false): string {
  if (/"<[^"<>]+>"/.test(value)) return "Replace the placeholders in < > first.";
  try {
    const read: unknown = JSON.parse(value);
    return object && (read === null || typeof read !== "object" || Array.isArray(read)) ? "Enter the values as a JSON object in { }." : "";
  } catch {
    return "This is not valid JSON. Check for a missing comma or quotation mark.";
  }
}

/** A path of dots would lead to another address. */
export const checkPath = (value: string): string => (/^\.{1,2}$/.test(value.trim()) ? "The value cannot contain only dots." : "");

/** What was typed, as the call takes it. */
export function givenOf(op: OperationDetail, typed: Typed, files: Record<string, Picked>): Given {
  const given: Given = {};
  for (const f of tryFieldsOf(op).filter((f) => !isBlank(typed[f.id]?.trim()))) {
    const place = f.place === "form" ? "body" : PLACES[f.place]!;
    const value = typed[f.id]!;
    // What stands in an address or a header is text, whatever the service reads in it.
    given[place] = { ...(given[place] as object), [f.name]: f.place === "form" || f.place === "query" ? valueOf(f, value) : value };
  }
  if (op.kind === "graphql") given.variables = readObject(typed[VARIABLES]) ?? {};
  if (writesBody(op)) given.body = bodyFrom(op.body!.as, typed[BODY] ?? "");
  if (Object.keys(files).length > 0) given.files = files;
  return given;
}

function bodyFrom(as: string, typed: string): unknown {
  if (typed.trim() === "") return undefined;
  return as === "text" ? typed : JSON.parse(typed);
}
