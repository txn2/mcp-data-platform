import { http, HttpResponse } from "msw";

import type { DatabaseTable, ExampleInput, MailboxInput, MailboxLook, TriedEvent, TriedRequest } from "@/api/admin/hooks/webhookEditor";
import { guessSignature, headerOf, looksLike, readExample, type Example } from "@/pages/webhooks/editor/example";
import { valueAt } from "@/pages/webhooks/editor/paths";
import { SENDERS } from "@/pages/webhooks/senders";
import { mockConnectionStore } from "../data/connectionStore";
import { ago, findMockWebhook, STORE, tableOf } from "../data/webhookStore";
import { problem } from "./connectionList";

// Trying a webhook source before it is saved (#3491 to #3493,
// internal/admin/webhooktryapi). A secret or password with "wrong" in it is
// refused, and a mail server with "down" in its name does not answer.

const ADMIN = "/api/v1/admin";
const NAME = /^[a-z][a-z0-9-]{0,62}$/;
const NO_FILES = "its scratch catalog does not read the files of the portal";

const text = (value: unknown) => (value === undefined || value === null ? "" : typeof value === "object" ? JSON.stringify(value) : String(value));

function eventsOf(body: unknown, { split, event_id_path: id, event_type_path: type, key_path: key }: ExampleInput["config"]): TriedEvent[] | string {
  const list = split ? valueAt(body, split) : [body];
  if (!Array.isArray(list)) return `there is no list at ${split}`;
  const at = (event: unknown, path?: string) => (path ? text(valueAt(event, path)) : "");
  return list.map((payload: unknown, i) => ({ event_id: at(payload, id) || `sha256:${i}9f0c2b7a41d8`, event_type: at(payload, type), key: at(payload, key), payload }));
}

/** Whether the sender would be taken for the one that is expected, and what would fit if not. */
function signed(example: Example, auth: ExampleInput["auth"], secret: string): Pick<TriedRequest, "state" | "reason" | "fits"> {
  if (!secret) return { state: "no_secret" };
  const needed = auth.preset ? (SENDERS[auth.preset]?.headers ?? []) : [auth.signature_header ?? auth.header ?? ""].filter(Boolean);
  const missing = needed.find((h) => headerOf(example, h) === undefined);
  if (missing) return { state: "refused", reason: `the request has no ${missing} header` };
  if (secret.includes("wrong")) return { state: "refused", reason: "the signature does not match" };
  if (auth.preset || auth.mode !== "hmac") return { state: "accepted" };
  const like = looksLike(example);
  if (like) return { state: "refused", reason: "the signature does not match", fits: { preset: like } };
  const guess = guessSignature(example);
  if (guess && (guess.signed ?? "body") !== (auth.signed ?? "body")) return { state: "refused", reason: "the signature does not match", fits: guess };
  return { state: "accepted" };
}

function tried({ source, request, auth, config }: ExampleInput): TriedRequest {
  const example = readExample(request) ?? { headers: [], body: undefined };
  const kept = source && findMockWebhook(source)?.source.auth.secret_set ? "stored" : "";
  const sender = signed(example, auth, auth.secret || kept);
  const events = example.body === undefined ? "the body is not JSON" : eventsOf(example.body, config);
  if (typeof events === "string") return { ...sender, ...(sender.state === "accepted" ? { state: "refused" as const, reason: events } : {}), events: [], total: 0, events_error: events, age_checked: false };
  return { ...sender, events: events.slice(0, 20), total: events.length, age_checked: false };
}

const FOLDERS = [["INBOX", 1204], ["Invoices", 310], ["Invoices/2026", 188], ["Archive", 8410], ["Sent", 95], ["Regional operations and store support/Invoices of the suppliers for all open stores", 41]] as const;
const NO_LOOK = { folders: [], more_folders: false, server_name: { name: "", in: 0, of: 0 }, server_name_certain: false };

function looked({ source, username, password, imap }: MailboxInput): MailboxLook {
  const saved = source ? findMockWebhook(source)?.source : undefined;
  const same = saved?.config.imap?.host === imap.host && saved.auth.username === username;
  if (!password && saved && !saved.auth.secret_set) return { state: "waiting", message: "The password is not entered yet.", ...NO_LOOK };
  if (!password && !same) return { state: "enter_again", message: "Enter the password.", ...NO_LOOK };
  if (imap.host.includes("down")) return { state: "down", message: `dial tcp: lookup ${imap.host}: no such host`, ...NO_LOOK };
  if (password?.includes("wrong")) return { state: "refused", message: "The mailbox did not accept the username or the password.", ...NO_LOOK };
  const name = imap.host === "imap.gmail.com" ? "mx.google.com" : "mx.example.com";
  return { state: "works", folders: FOLDERS.map(([folder, messages]) => ({ name: folder, messages })), more_folders: false, server_name: { name, in: 50, of: 50 }, server_name_certain: true };
}

const OTHER = "it has other columns than an outbox";
const TABLES: DatabaseTable[] = [
  { name: "shop.outbox", outbox: true, usable: true, waiting: { rows: 2, more: false, oldest: ago(0.2) } },
  { name: "public.outbox", outbox: true, usable: true, waiting: { rows: 0, more: false, oldest: null } },
  { name: "audit.outbox", outbox: true, usable: false, why: "The user of the connection may not delete rows in it" },
  ...["public.orders", "public.customers", "public.stores", ...Array.from({ length: 24 }, (_, i) => `archive.orders_${2000 + i}`)].map((name) => ({ name, outbox: false, usable: false, why: OTHER })),
];

export const webhookEditorHandlers = [
  http.get(`${ADMIN}/webhooks/name-available`, ({ request }) => {
    const name = new URL(request.url).searchParams.get("name") ?? "";
    if (!NAME.test(name) || name === "new") return HttpResponse.json({ available: false, reason: "name must start with a lowercase letter" });
    if (findMockWebhook(name)) return HttpResponse.json({ available: false, reason: "a webhook source with that name already exists" });
    return HttpResponse.json({ available: true, path: `/hooks/${name}`, table: tableOf(name) });
  }),

  http.get(`${ADMIN}/webhooks/connections`, () => {
    const trino = mockConnectionStore().filter((c) => c.kind === "trino").map((c) => c.name).filter((n) => n !== STORE);
    return HttpResponse.json({ items: [{ name: STORE, description: "Events and files of the portal", can_store: true }, ...trino.map((name) => ({ name, can_store: false, why: NO_FILES }))] });
  }),

  http.post(`${ADMIN}/webhooks/connections/:name/check`, ({ params }) =>
    HttpResponse.json(params.name === STORE ? { works: true } : { works: false, why: NO_FILES, details: "Access Denied: Cannot execute procedure system.register_partition" })),

  http.post(`${ADMIN}/webhooks/try/request`, async ({ request }) => HttpResponse.json(tried((await request.json()) as ExampleInput))),
  http.post(`${ADMIN}/webhooks/try/mailbox`, async ({ request }) => HttpResponse.json(looked((await request.json()) as MailboxInput))),

  http.get(`${ADMIN}/webhooks/databases/:name/tables`, ({ params }) => {
    const known = mockConnectionStore().some((c) => c.kind === "appdb" && c.name === params.name);
    return known ? HttpResponse.json({ items: TABLES, more: false }) : problem(503, "The database did not answer: connection refused.");
  }),
];
