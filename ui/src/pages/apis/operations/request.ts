import type { OperationDetail, Parameter, Values } from "@/api/apis/operations";
import { sampleOf, shapeOf } from "./shape";

// The request to copy (#3425): for a terminal, for an automation, for an
// assistant. It never holds a credential: the portal signs in to the service,
// and a value that names one is left for the reader to put in.

const SECRET = /pass(word|wd|phrase)|secret|token|credential|authorization|cookie|api[-_]?key|private[-_]?key|signature|^auth$/i;

/** Whether a value of this name signs something in. Such a value is sent, and never shown again. */
export const isSecretName = (name: string): boolean => SECRET.test(name);

const HIDDEN = (name: string) => `<${name}>`;

/** The same value without its secrets. */
export function withoutSecrets(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(withoutSecrets);
  if (value === null || typeof value !== "object") return value;
  return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, isSecretName(k) && (typeof v !== "object" || v === null) ? HIDDEN(k) : withoutSecrets(v)]));
}

type Place = "path_params" | "query_params" | "headers" | "variables";
export const PLACES: Partial<Record<Parameter["in"], Place>> = { path: "path_params", query: "query_params", header: "headers", argument: "variables" };

export const isBlank = (value: unknown): boolean => value === undefined || value === "" || value === null;

/** What is sent beside a body: the values given, and what is still needed in < >. */
function params({ parameters, shapes }: OperationDetail, place: Place, given?: Values): Record<string, unknown> | undefined {
  const values = given?.[place] ?? {};
  const known = parameters.filter((p) => PLACES[p.in] === place);
  const out = Object.fromEntries(known.filter((p) => p.required || !isBlank(values[p.name])).map((p) => [p.name, isBlank(values[p.name]) ? wanted(p, shapes) : values[p.name]]));
  return Object.keys(out).length > 0 ? out : undefined;
}

function wanted(p: Parameter, shapes: OperationDetail["shapes"]) {
  if (isSecretName(p.name)) return HIDDEN(p.name);
  const { schema } = shapeOf(p.schema, shapes);
  return p.in === "path" && !schema.enum ? HIDDEN(p.name) : sampleOf(p.schema, shapes);
}

/** The body as an example, or the one that was given. */
export const bodyOf = ({ body, shapes }: OperationDetail, given?: Values): unknown => given?.body ?? (body?.schema ? sampleOf(body.schema, shapes) : undefined);

/** Everything the call sends, with an example where nothing was given. */
export const valuesOf = (op: OperationDetail, given?: Values): Values => {
  const all: Values = { path_params: params(op, "path_params", given), query_params: params(op, "query_params", given), headers: params(op, "headers", given), body: bodyOf(op, given) };
  return withoutSecrets(Object.fromEntries(Object.entries(all).filter(([, v]) => v !== undefined))) as Values;
};

/** The path with its values in place. What is still missing stays in < >. */
export const pathOf = (path: string, values: Record<string, unknown> = {}): string =>
  path.replace(/\{([^}]+)\}/g, (_, name: string) => {
    const value = String(values[name] ?? HIDDEN(name));
    return /^<.*>$/.test(value) ? value : encodeURIComponent(value);
  });

/** One text for a shell, whatever is in it. */
export const quoted = (text: string): string => `'${text.split("'").join(`'\\''`)}'`;

/** Several lines, the later ones moved in under the first. */
export const indented = (value: unknown): string => JSON.stringify(value, null, 2).split("\n").join("\n  ");

export function curlOf(origin: string, connection: string, op: OperationDetail, given?: Values): string {
  const { path_params, ...rest } = valuesOf(op, given);
  const call = { method: op.method, path: pathOf(op.path, path_params), ...rest };
  return [
    `curl -sS -X POST ${quoted(`${origin}/api/v1/gateway/${encodeURIComponent(connection)}/invoke`)}`,
    `  -H 'Content-Type: application/json'`,
    // In double quotes, so that the shell puts the reader's own key in.
    `  -H "X-API-Key: $MCP_API_KEY"`,
    `  -d ${quoted(indented(call))}`,
  ].join(" \\\n");
}

const WORDS = new Map<unknown, string>([[null, "None"], [true, "True"], [false, "False"]]);

/** A value as the code of an automation writes it. */
export function starlark(value: unknown, by = ""): string {
  const word = WORDS.get(value);
  if (word) return word;
  const more = `${by}    `;
  if (Array.isArray(value)) return value.length ? `[\n${value.map((v) => `${more}${starlark(v, more)}`).join(",\n")}\n${by}]` : "[]";
  if (typeof value !== "object") return JSON.stringify(value);
  const entries = Object.entries(value as object);
  return entries.length ? `{\n${entries.map(([k, v]) => `${more}${JSON.stringify(k)}: ${starlark(v, more)}`).join(",\n")}\n${by}}` : "{}";
}

/** The values of a GraphQL operation: those given, or its own example. */
export const variablesOf = (op: OperationDetail, given?: Values): Record<string, unknown> => given?.variables ?? readObject(op.variables) ?? {};

export function readObject(text = ""): Record<string, unknown> | undefined {
  try {
    const value: unknown = JSON.parse(text);
    return value !== null && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : undefined;
  } catch {
    return undefined;
  }
}

export const graphOf = (op: OperationDetail, given?: Values): string => `${op.document ?? ""}\n\n# Variables\n${JSON.stringify(withoutSecrets(variablesOf(op, given)), null, 2)}`;

export function automationOf(connection: string, op: OperationDetail, given?: Values): string {
  if (op.kind === "graphql") {
    return `QUERY = """\n${op.document ?? ""}\n"""\n\nanswer = platform.call("graphql_query", ${starlark({ connection, query: "QUERY", variables: withoutSecrets(variablesOf(op, given)) }).replace('"query": "QUERY"', '"query": QUERY')})`;
  }
  return `answer = platform.call("api_invoke_endpoint", ${starlark({ connection, operation_id: op.id, ...(op.spec && { spec: op.spec }), ...valuesOf(op, given) })})`;
}

const lowerFirst = (text: string) => text.slice(0, 1).toLowerCase() + text.slice(1);

export const assistantOf = (connection: string, { id, summary }: OperationDetail): string =>
  `Use the operation ${id} on the connection ${connection}.${summary ? ` It ${lowerFirst(summary.replace(/\.$/, ""))}.` : ""}`;

/** Whether a request has parts that still have to be replaced. */
export const hasGaps = (text: string): boolean => /<[^<>\n]+>/.test(text);

