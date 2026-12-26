import type { SignatureFit } from "@/api/admin/hooks/webhookEditor";
import type { WebhookPostgres } from "@/api/admin/types";
import { SENDERS } from "../senders";
import type { DraftAuth } from "./draft";
import { pathsIn, sayPath } from "./paths";

// An example request that a person pasted. The server judges it; here only its
// fields are read, to choose from, and the look of its headers.

export interface Example {
  headers: [name: string, value: string][];
  /** What the body holds. Undefined when it is no JSON object or list. */
  body: unknown;
  /** Why no fields can be shown. */
  trouble?: "none" | "json";
}

const HEADER = /^([A-Za-z0-9_-]+):\s*(.*)$/;

export function readExample(text: string): Example | null {
  const all = text.replace(/\r\n/g, "\n").trim();
  if (!all) return null;
  const starts = /^[[{]/.test(all);
  const gap = all.search(/\n\s*\n/);
  const head = starts ? "" : gap < 0 ? all : all.slice(0, gap);
  const rest = starts ? all : gap < 0 ? "" : all.slice(gap).trim();
  const headers = head.split("\n").flatMap((line) => { const [, name, value] = HEADER.exec(line.trim()) ?? []; return name ? [[name, (value ?? "").trim()] as [string, string]] : []; });
  if (!rest) return { headers, body: undefined, trouble: "none" };
  try {
    const body: unknown = JSON.parse(rest);
    return body && typeof body === "object" ? { headers, body } : { headers, body: undefined, trouble: "json" };
  } catch {
    return { headers, body: undefined, trouble: "json" };
  }
}

export const headerOf = ({ headers }: Example, name = ""): string | undefined => headers.find(([n]) => n.toLowerCase() === name.trim().toLowerCase())?.[1];

/** A known sender whose own header is in the request. */
export const looksLike = (example: Example): string | undefined => Object.keys(SENDERS).find((id) => SENDERS[id]!.own && headerOf(example, SENDERS[id]!.headers?.[0]) !== undefined);

const BY_HEX: Record<number, string> = { 40: "sha1", 64: "sha256", 128: "sha512" };
const byBase64 = (length: number) => (length < 40 ? "sha1" : length < 50 ? "sha256" : "sha512");

type Found = Partial<Record<Exclude<keyof DraftAuth, "mode" | "tolerance_seconds">, string>>;

const HEX = /[0-9a-f]{40,128}$/i;
const BASE64 = /^([A-Za-z0-9]+[= ,])?([A-Za-z0-9+/]{27,86}={0,2})$/;

function hexSignature(name: string, value: string): Found | null {
  const hex = HEX.exec(value)?.[0] ?? "";
  const algorithm = BY_HEX[hex.length];
  if (!algorithm) return null;
  const before = value.slice(0, -hex.length);
  const time = /\d{10,13}/.exec(before)?.[0];
  const found = { signature_header: name, algorithm, encoding: "hex" };
  if (time) return { ...found, header_pattern: `${before.replace(time, "{timestamp}")}{signature}` };
  return /^([A-Za-z0-9_-]+[=:, ])?$/.test(before) ? { ...found, prefix: before } : null;
}

/** What a header's value says, when it looks like a signature. */
function signatureIn(name: string, value: string): Found | null {
  if (/^t=\d+,v1=[0-9a-f]+/.test(value)) return { signature_header: name, header_format: "stripe", algorithm: "sha256", encoding: "hex" };
  const hex = hexSignature(name, value);
  // Many a header holds something in Base64, so its name has to say that this one is a signature.
  if (hex || !/sign|hmac/i.test(name)) return hex;
  const [, prefix = "", text] = BASE64.exec(value) ?? [];
  return text ? { signature_header: name, algorithm: byBase64(text.length), encoding: "base64", prefix } : null;
}

const isTime = (value: unknown) => /^\d{10}(\d{3})?$/.test(String(value));

/** Where the time of sending is, for a header that does not hold it with the signature. */
function timeIn({ headers, body }: Example): Found {
  const header = headers.find(([n, v]) => /time|date/i.test(n) && isTime(v))?.[0];
  if (header) return { timestamp_header: header };
  const field = body ? pathsIn(body).find((p) => !p.list && /time/i.test(sayPath(p.path).split(".").pop() ?? "") && isTime(p.value)) : undefined;
  return field ? { timestamp_path: field.path } : {};
}

/**
 * The settings of a signature as far as the look of the request tells them.
 * What is signed is a guess until the server has tried it with the secret.
 */
export function guessSignature(example: Example): Found | null {
  const all = example.headers.flatMap(([n, v]) => signatureIn(n, v) ?? []);
  // Some send an old and a new signature. The longer one is the new one.
  const best = all.find((f) => f.algorithm !== "sha1") ?? all[0];
  if (!best) return null;
  if (best.header_format || best.header_pattern) return best.header_pattern ? { ...best, signed: "timestamp.body" } : best;
  const time = timeIn(example);
  return { ...best, ...time, signed: time.timestamp_header ? "timestamp.body" : "body" };
}

/** The settings that the server found to fit, in the place of those that did not. */
export function withFit(auth: DraftAuth, { preset, ...fit }: SignatureFit): DraftAuth {
  if (preset) return { mode: "hmac", preset };
  return { mode: "hmac", tolerance_seconds: auth.tolerance_seconds, ...fit };
}

const DAY_ONE = "2026-01-05T09:30:00Z";
const ROW = { outbox_id: 48210, table: "public.orders", op: "INSERT", row: { id: 10482, status: "new" }, created_at: DAY_ONE };
const NOTIFICATION = { channel: "orders", payload: { id: 10482, status: "new" }, pid: 3321 };

/** What an event of a database looks like (internal/webhook/whpg). */
export const databaseExample = (mode: WebhookPostgres["mode"] | null | undefined): object => (mode === "notify" ? NOTIFICATION : ROW);
