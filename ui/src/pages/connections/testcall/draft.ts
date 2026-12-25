import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import type { TestCall } from "@/api/admin/hooks/connectionHandlers";
import type { OperationDetail, OperationRef } from "@/api/apis/operations";
import { jsonMistake } from "@/lib/documentJson";
import { homeZone, momentOf } from "@/lib/fieldTime";
import { readObject } from "@/pages/apis/operations/request";
import { givenOf, startOf, type Typed } from "@/pages/apis/operations/tryFields";
import type { Given } from "@/pages/apis/operations/use";
import { PERSONA } from "../handlers/draft";

// The call that is tried on the handlers (#3464), as the form holds it and as
// the tool gets it.

export type Written = "sql" | "query" | "operation" | "json";

/** How a call of this kind of connection is written. */
export const writtenAs = (kind: ListedConnection["kind"]): Written => (({ trino: "sql", graphql: "query", api: "operation" }) as Partial<Record<string, Written>>)[kind] ?? "json";

/** The tools of each kind, and what they do with the answer. A kind that is not here is called by the names of its own tools. */
export const TOOLS: Partial<Record<ListedConnection["kind"], { label: string; options: { value: string; label: string }[] }>> = {
  api: { label: "What happens with the answer", options: [{ value: "api_invoke_endpoint", label: "Give the answer" }, { value: "api_export", label: "Save the answer as a file" }] },
  graphql: { label: "What happens with the answer", options: [{ value: "graphql_query", label: "Give the answer" }, { value: "graphql_export", label: "Save the answer as a file" }] },
  trino: { label: "What the call does", options: [{ value: "trino_query", label: "Read data" }, { value: "trino_execute", label: "Change data" }, { value: "trino_export", label: "Save the result as a file" }] },
};

export interface CallDraft {
  /** An address, or `persona:support`. */
  who: string | null;
  tool: string;
  /** An operation of the description, or a method and a path as somebody typed them. */
  op: OperationRef | null;
  line: string;
  /** What the operation is sent, from a call that was made. */
  given: Given;
  /** What was typed in its fields. Nothing until one is changed. */
  typed: Typed | null;
  /** What a typed method and path send. */
  body: string;
  sql: string;
  query: string;
  variables: string;
  /** The whole call as JSON, while it is written that way. */
  json: string | null;
  at: string;
  answer: string;
}

export const emptyDraft = (kind: ListedConnection["kind"]): CallDraft => ({
  who: null, tool: TOOLS[kind]?.options[0]?.value ?? "", op: null, line: "", given: {}, typed: null, body: "", sql: "", query: "", variables: "", json: writtenAs(kind) === "json" ? "{}" : null, at: "", answer: "",
});

const LINE = /^(GET|POST|PUT|PATCH|DELETE|HEAD) (\/\S*)$/i;
export const isLine = (text: string): boolean => LINE.test(text.trim());

/** Where JSON is wrong, in words, or "". */
export function jsonProblem(text: string): string {
  const wrong = jsonMistake(text);
  return wrong ? `This is not valid JSON. Line ${wrong.line}: ${wrong.why}` : "";
}

export const objectProblem = (text: string, what: string): string => jsonProblem(text) || (readObject(text) ? "" : `Write ${what} as one object, in { }.`);

const METHOD = /^(GET|POST|PUT|PATCH|DELETE|HEAD)$/i;

function requestProblem(call: Record<string, unknown>): string {
  if (call.operation_id) return "";
  if (!METHOD.test(String(call.method ?? ""))) return "“method” has to be GET, POST, PUT, PATCH, DELETE or HEAD.";
  return typeof call.path === "string" && call.path.startsWith("/") ? "" : "“path” is needed. It starts with /.";
}

const textProblem = (name: string) => (call: Record<string, unknown>): string => {
  const value = call[name];
  return typeof value === "string" && value.trim() ? "" : `“${name}” is needed, as text.`;
};

const PROBLEMS: Record<Written, (call: Record<string, unknown>) => string> = { sql: textProblem("sql"), query: textProblem("query"), operation: requestProblem, json: () => "" };

/** What is wrong with a whole call that is written as JSON, or "". */
export const callProblem = (kind: ListedConnection["kind"], text: string): string => objectProblem(text, "the call") || PROBLEMS[writtenAs(kind)](readObject(text) ?? {});

const parsed = (text: string): unknown => (text.trim() ? JSON.parse(text) : undefined);
const without = (all: Record<string, unknown>) => Object.fromEntries(Object.entries(all).filter(([, v]) => v !== undefined));

/** What is typed in the fields of the operation, those of the last call until then. */
export const typedOf = (d: CallDraft, op: OperationDetail): Typed => d.typed ?? startOf(op, d.given);

const WRITE: Record<Exclude<Written, "json">, (d: CallDraft, op?: OperationDetail) => Record<string, unknown>> = {
  sql: (d) => ({ sql: d.sql }),
  query: (d) => without({ query: d.query, variables: parsed(d.variables) }),
  operation: (d, op) => {
    if (d.op) return without({ operation_id: d.op.id, spec: d.op.spec || undefined, ...(op ? givenOf(op, typedOf(d, op), {}) : d.given) });
    const [, method = "", path = ""] = LINE.exec(d.line.trim()) ?? [];
    return without({ method: method.toUpperCase(), path, body: parsed(d.body) });
  },
};

/** What the tool gets. */
export function argumentsOf(kind: ListedConnection["kind"], d: CallDraft, op?: OperationDetail): Record<string, unknown> {
  const written = writtenAs(kind);
  if (d.json !== null || written === "json") return readObject(d.json ?? "{}") ?? {};
  return WRITE[written](d, op);
}

/** What the form has a field for. */
const FIELDS: Record<Written, string[]> = {
  sql: ["sql"], query: ["query", "variables"], json: [],
  operation: ["operation_id", "spec", "path_params", "query_params", "headers", "body", "method", "path"],
};

const text = (value: unknown): string => (value === undefined ? "" : JSON.stringify(value, null, 2));

function operationFrom(call: Record<string, unknown>): Partial<CallDraft> | string {
  const { operation_id: id, spec, method, path, ...given } = call as Given & { operation_id?: string; spec?: string; method?: string; path?: string };
  if (id) return { op: { id, spec: spec ?? "" }, line: "", given, typed: null };
  if (given.query_params || given.headers) return "The form has no field for “query_params” and “headers” of a path that is typed. Stay in JSON.";
  return { op: null, line: `${method ?? "GET"} ${path ?? "/"}`, given: {}, typed: null, body: text(given.body) };
}

const READ: Record<Written, (call: Record<string, unknown>) => Partial<CallDraft> | string> = {
  sql: (call) => ({ sql: String(call.sql ?? "") }),
  query: (call) => ({ query: String(call.query ?? ""), variables: text(call.variables) }),
  operation: operationFrom,
  json: (call) => ({ json: text(call) }),
};

/** The form for a call, or what it has no field for. */
export function fromArguments(kind: ListedConnection["kind"], call: Record<string, unknown>): Partial<CallDraft> | string {
  const written = writtenAs(kind);
  const odd = written !== "json" && Object.keys(call).find((k) => !FIELDS[written].includes(k));
  return odd ? `The form has no field for “${odd}”. Stay in JSON, or remove it.` : READ[written](call);
}

/** The question to the server. */
export function testOf(kind: ListedConnection["kind"], d: CallDraft, op?: OperationDetail): TestCall {
  const persona = d.who?.startsWith(PERSONA);
  return {
    tool: d.tool, arguments: argumentsOf(kind, d, op),
    ...(persona ? { as_persona: d.who!.slice(PERSONA.length) } : { as_user: d.who ?? "" }),
    ...(d.at && { at: momentOf(d.at, homeZone())?.at.toISOString() }),
    ...(d.answer.trim() && { result: JSON.parse(d.answer) as unknown }),
  };
}
