import type { CallRecord, FileSent } from "@/api/admin/types/calls";
import type { SentValues } from "@/api/portal/hooks/calls";
import { whatRan } from "../words";

// The request of a call as a person reads it: its line, then everything that
// was sent with it by name. A stored file is named by the part it was, since
// its own name is only for those who may open it (#3201).

const holder = (value: unknown): value is Record<string, unknown> => value !== null && typeof value === "object" && !Array.isArray(value);

/** The content as fields: the object itself, or a text that holds one. */
function fieldsOf(body: unknown): Record<string, unknown> | undefined {
  if (holder(body)) return body;
  if (typeof body !== "string") return undefined;
  try {
    const read: unknown = JSON.parse(body);
    return holder(read) ? read : undefined;
  } catch {
    return undefined;
  }
}

const isFile = (value: unknown) => holder(value) && "content_ref" in value;

function sayField(value: unknown): string {
  if (typeof value === "string") return value;
  if (holder(value) && ("content" in value || "content_base64" in value)) return String(value.filename ?? value.content_type ?? "typed in the call");
  return JSON.stringify(value);
}

const linesOf = (fields: Record<string, unknown>): string[] =>
  Object.entries(fields).flatMap(([name, value]) => [value].flat().filter((v) => !isFile(v)).map((v) => `${name}: ${sayField(v)}`));

const sayFile = ({ part, version }: FileSent) => `${part || "The whole content"}: a file, version ${version}`;

/** What was sent with the call, when it is still kept. */
export interface Sent {
  path_params?: unknown;
  query_params?: unknown;
  body?: unknown;
}

const PARTS: [part: keyof SentValues, title: string][] = [["path_params", "In the address"], ["query_params", "In the search"], ["headers", "Headers"], ["body", "Content"]];
const sayValue = (value: unknown): string => (typeof value === "string" ? value : JSON.stringify(value));

/** Everything that is published of what a request sent. Nothing is shortened: who publishes it must see all of it. */
export const publishedText = (values: SentValues): string =>
  PARTS.flatMap(([part, title]) => {
    const value = values[part];
    if (value === undefined || value === null) return [];
    const lines = holder(value) ? Object.entries(value).map(([name, v]) => `${name}: ${sayValue(v)}`) : [sayValue(value)];
    return lines.length > 0 ? [[title, ...lines].join("\n")] : [];
  }).join("\n\n");

export function requestText(call: CallRecord, sent: Sent = {}): string {
  const fields = fieldsOf(sent.body);
  const text = !fields && typeof sent.body === "string" ? [sent.body] : [];
  const parts = [
    ...linesOf(fieldsOf(sent.path_params) ?? {}),
    ...linesOf(fieldsOf(sent.query_params) ?? {}),
    ...linesOf(fields ?? {}),
    ...text,
    ...(call.files_sent ?? []).map(sayFile),
  ];
  return [whatRan(call), ...(parts.length > 0 ? ["", ...parts] : [])].join("\n");
}
