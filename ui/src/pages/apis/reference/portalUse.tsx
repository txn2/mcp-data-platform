import { callHere } from "@/api/apis/callHere";
import type { CallAnswer, OperationDetail, Values } from "@/api/apis/operations";
import type { Picked } from "@/lib/upload";
import { bodyOf, indented, isBlank, isSecretName, pathOf, quoted, valuesOf } from "../operations/request";
import type { Given, OperationUse, RequestForm } from "../operations/use";

// What a program sends to an operation of the portal, and trying one (#3460).

/** The start of every address, on the portal that is open. */
export const apiAddress = () => `${window.location.origin}/api/v1`;

const query = (values: Record<string, unknown> = {}) => {
  const all = Object.entries(values).map(([k, v]) => `${k}=${/^<.*>$/.test(String(v)) ? String(v) : encodeURIComponent(String(v))}`);
  return all.length ? `?${all.join("&")}` : "";
};

function formLines(op: OperationDetail, given?: Given): string[] {
  const values = (bodyOf(op, given) ?? {}) as Record<string, unknown>;
  const files = given?.files ?? {};
  const isFile = (name: string) => name in files || /binary/.test(op.body?.schema?.properties?.[name]?.format ?? "");
  return Object.entries({ ...values, ...files }).map(([name, value]) => `  -F ${quoted(isFile(name) ? `${name}=@${files[name]?.name ?? `<${name}>`}` : `${name}=${String(value)}`)}`);
}

function fileLines(picked?: Picked): string[] {
  return [`  -H 'Content-Type: ${picked?.file?.type || "application/octet-stream"}'`, `  --data-binary ${quoted(`@${picked?.name ?? "<file>"}`)}`];
}

const BODY_LINES: Record<string, (op: OperationDetail, body: unknown, given?: Given) => string[]> = {
  form: (op, _body, given) => formLines(op, given),
  file: (_op, _body, given) => fileLines(given?.files?.file),
  text: (_op, body) => ["  -H 'Content-Type: text/plain'", `  --data-raw ${quoted(isBlank(body) ? "<text>" : String(body))}`],
  json: (_op, body) => ["  -H 'Content-Type: application/json'", `  -d ${quoted(indented(body ?? {}))}`],
};

const bodyLines = (op: OperationDetail, body: unknown, given?: Given): string[] => (op.body ? (BODY_LINES[op.body.as] ?? BODY_LINES.json!)(op, body, given) : []);

const SIGN_IN = { key: `  -H "X-API-Key: $MCP_API_KEY"`, token: `  -H "Authorization: Bearer $TOKEN"` };

export function portalCurl(op: OperationDetail, how: keyof typeof SIGN_IN | null, given?: Given): string {
  const { path_params, query_params, headers = {}, body }: Values = valuesOf(op, given);
  return [
    `curl -sS${op.method === "GET" ? "" : ` -X ${op.method}`} ${quoted(`${apiAddress()}${pathOf(op.path, path_params)}${query(query_params)}`)}`,
    // In double quotes, so that the shell puts the reader's own key in.
    ...(how ? [SIGN_IN[how]] : []),
    ...Object.entries(headers).map(([name, value]) => `  -H ${quoted(`${name}: ${String(value)}`)}`),
    ...bodyLines(op, body, given),
  ].join(" \\\n");
}

const NOT_YOURS = "This operation is called by the sign-in service, not by your program.";

function formsOf(op: OperationDetail, given?: Given): RequestForm[] {
  if (op.for === "link") return [{ id: "none", label: "curl", text: portalCurl(op, null, given), note: op.callback ? NOT_YOURS : "No key required. The link itself gives access." }];
  return [
    { id: "key", label: "API key", text: portalCurl(op, "key", given), note: "Requires an API key of this portal in MCP_API_KEY with permission for this operation." },
    { id: "token", label: "Sign-in token", text: portalCurl(op, "token", given), note: "Requires the sign-in token of a person in TOKEN. The call is recorded for this person." },
  ];
}

const isKey = (name: string, value: unknown) => typeof value === "string" && value !== "" && (isSecretName(name) || (name === "key" && /^[\w-]{20,}$/.test(value)));

/** An answer that creates a key holds it once. The page does not show it: it could stay on a screen or in a picture. */
export function withoutKeys(answer: CallAnswer): CallAnswer {
  let hidden = false;
  const read = (value: unknown): unknown => {
    if (Array.isArray(value)) return value.map(read);
    if (value === null || typeof value !== "object") return value;
    return Object.fromEntries(Object.entries(value).map(([name, v]) => {
      if (!isKey(name, v)) return [name, read(v)];
      hidden = true;
      return [name, `<${name}>`];
    }));
  };
  const body = read(answer.body);
  return { ...answer, body, hidden };
}

export const portalUse: OperationUse = {
  remembers: "api-reference:request",
  forms: formsOf,
  tryIt: (op) => op.try === "here" ? {
    target: "this portal",
    rules: "The request is sent with your account. No key is needed.",
    warns: "The request is sent with your account.",
    send: ({ path_params, query_params, headers, body, files }) => callHere(op, { path: pathOf(op.path, path_params), query: query_params, headers, body, files }).then(withoutKeys),
  } : undefined,
};
