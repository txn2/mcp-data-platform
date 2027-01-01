import { authHeaders } from "@/api/portal/client";
import { applyCsrfHeader } from "@/api/csrf";
import { withSession } from "@/lib/desktopApp";
import type { CallAnswer, OperationDetail } from "./operations";

// Trying an operation of the portal itself (#3460). The browser sends it, with
// the sign-in of the person who looks at the page.

const API = "/api/v1";
/** No more of an answer is read than can be looked at. */
const MOST = 200_000;
/** An answer that never ends is cut off here. */
const LONGEST_MS = 10_000;

export interface HereCall {
  path: string;
  query?: Record<string, unknown>;
  headers?: Record<string, unknown>;
  body?: unknown;
  /** By field, for a form; the whole body under "file". */
  files?: Record<string, { name: string; file?: File }>;
}

const textOf = (value: unknown) => (typeof value === "object" ? JSON.stringify(value) : String(value));

function queryOf(query: Record<string, unknown> = {}): string {
  const asked = new URLSearchParams();
  for (const [name, value] of Object.entries(query)) for (const one of Array.isArray(value) ? value : [value]) asked.append(name, textOf(one));
  return asked.size > 0 ? `?${asked}` : "";
}

function formOf({ body, files = {} }: HereCall): FormData {
  const form = new FormData();
  for (const [name, value] of Object.entries((body as object | undefined) ?? {})) form.append(name, textOf(value));
  for (const [name, { file }] of Object.entries(files)) if (file) form.append(name, file);
  return form;
}

/** The body as it is sent, and what it is. A form says that itself. */
function bodyOf(op: OperationDetail, call: HereCall): { body?: BodyInit; type?: string } {
  const as = op.body?.as;
  if (as === "form") return { body: formOf(call) };
  if (as === "file") {
    const file = call.files?.file?.file;
    return { body: file, type: file?.type || "application/octet-stream" };
  }
  if (call.body === undefined) return {};
  return as === "text" ? { body: String(call.body), type: "text/plain" } : { body: JSON.stringify(call.body), type: "application/json" };
}

/** The start of what comes back, however long it is. */
async function startOf(res: Response): Promise<{ text: string; cut: boolean }> {
  const reader = res.body?.getReader();
  if (!reader) return { text: "", cut: false };
  const words = new TextDecoder();
  const late = setTimeout(() => void reader.cancel(), LONGEST_MS);
  let text = "";
  for (let part = await reader.read(); !part.done; part = await reader.read()) {
    text += words.decode(part.value, { stream: true });
    if (text.length > MOST) {
      void reader.cancel();
      clearTimeout(late);
      return { text: text.slice(0, MOST), cut: true };
    }
  }
  clearTimeout(late);
  return { text, cut: false };
}

const isText = (type: string) => /json|^text\/|xml|javascript/.test(type);

function readBody(text: string, type: string): unknown {
  if (!/json/.test(type)) return text;
  try {
    return JSON.parse(text) as unknown;
  } catch {
    return text;
  }
}

/** Sends one operation of the portal and reads what it answers, an error too. */
export async function callHere(op: OperationDetail, call: HereCall): Promise<CallAnswer> {
  const { body, type } = bodyOf(op, call);
  const headers: Record<string, string> = { ...authHeaders(), ...(type && { "Content-Type": type }) };
  for (const [name, value] of Object.entries(call.headers ?? {})) headers[name] = String(value);
  applyCsrfHeader(headers, op.method);
  const from = performance.now();
  const res = await withSession(() => fetch(`${API}${call.path}${queryOf(call.query)}`, { method: op.method, headers, body, credentials: "include" }));
  const kind = res.headers.get("Content-Type") ?? "";
  const answer = { outcome: "answered" as const, status: res.status, took_ms: Math.round(performance.now() - from) };
  const bytes = Number(res.headers.get("Content-Length") ?? 0);
  if (!isText(kind) && kind !== "") {
    void res.body?.cancel();
    return { ...answer, file: kind.split(";")[0], bytes };
  }
  const { text, cut } = await startOf(res);
  return { ...answer, body: readBody(text, kind), cut, bytes: bytes || text.length };
}
