import { http, HttpResponse } from "msw";

import type { NotificationPrefs } from "@/api/portal/hooks/notifications";
import { mockOwn } from "../data/ownSettings";
import { problem } from "./answers";

// Settings and Profile (#3433, #3434): emails, API keys and mailbox passwords.
// A password with "wrong" in it is not accepted by the mailbox.

const BASE = "/api/v1/portal";
const HOUR_MS = 3_600_000;
const MOST = 25;
/** These routes answer {error}, not a problem document. */
const refused = (status: number, error: string) => HttpResponse.json({ error }, { status });

let tried = "";

export const ownSettingsHandlers = [
  http.get(`${BASE}/notification-prefs`, () => HttpResponse.json(mockOwn.prefs)),
  http.put(`${BASE}/notification-prefs`, async ({ request }) => {
    const { categories } = (await request.json()) as Partial<NotificationPrefs>;
    mockOwn.prefs = { ...mockOwn.prefs, categories: { ...mockOwn.prefs.categories, ...categories } };
    return HttpResponse.json(mockOwn.prefs);
  }),

  http.get(`${BASE}/api-keys`, () => HttpResponse.json({ keys: mockOwn.keys, total: mockOwn.keys.length })),
  http.post(`${BASE}/api-keys`, async ({ request }) => {
    const { name, expires_in } = (await request.json()) as { name: string; expires_in?: string };
    if (mockOwn.keys.some((k) => k.name.toLowerCase() === name.toLowerCase())) return refused(409, `you already have a key named "${name}"`);
    if (mockOwn.keys.length >= MOST) return refused(409, "you already hold 25 API keys, which is the most one account may hold. Revoke one to issue another.");
    const expires_at = expires_in && new Date(Date.now() + parseInt(expires_in, 10) * HOUR_MS).toISOString();
    const made = { name, roles: ["admin"], ...(expires_at && { expires_at }) };
    mockOwn.keys = [{ ...made, set_in: "portal", made_at: new Date().toISOString() }, ...mockOwn.keys];
    return HttpResponse.json({ ...made, key: "example0000only0000not0000a0000real0000key0000000000000000000000", warning: "Store this key securely. It will not be shown again." }, { status: 201 });
  }),
  http.post(`${BASE}/api-keys/:name/confirm`, ({ params }) => {
    if (!mockOwn.keys.some((k) => k.name === params.name)) return refused(404, "This key does not exist.");
    mockOwn.keys = mockOwn.keys.map((k) => (k.name === params.name ? { ...k, unconfirmed: undefined } : k));
    return HttpResponse.json({ status: "confirmed" });
  }),
  http.delete(`${BASE}/api-keys/:name`, ({ params }) => {
    const left = mockOwn.keys.filter((k) => k.name !== params.name);
    if (left.length === mockOwn.keys.length) return refused(404, "This key does not exist.");
    mockOwn.keys = left;
    return HttpResponse.json({ status: "deleted" });
  }),

  http.get(`${BASE}/mailbox-passwords`, () => HttpResponse.json({ cards: mockOwn.boxes })),
  http.put(`${BASE}/mailbox-passwords/:name`, async ({ params, request }) => {
    const { password, host, username } = (await request.json()) as { password?: string; host?: string; username?: string };
    const box = mockOwn.boxes.find((b) => b.source === params.name);
    if (!box) return problem(403, `You are no longer the person who sets the password for ${String(params.name)}. Ask an administrator.`);
    if (!password) return problem(400, "a password is required");
    if (host !== box.host || username !== box.username) return problem(409, "The mailbox was changed in the meantime. Look at which one it is now, then enter the password again. Nothing was saved.");
    tried = password;
    const card = { ...box, set: true, set_by: "sarah.chen@example.com", set_at: new Date().toISOString() };
    mockOwn.boxes = mockOwn.boxes.map((b) => (b === box ? card : b));
    return HttpResponse.json(card);
  }),
  http.post(`${BASE}/mailbox-passwords/:name/try`, () =>
    HttpResponse.json(tried.includes("wrong")
      ? { works: false, outcome: "refused", message: "The mailbox did not accept the password. Check it and enter it again." }
      : { works: true, outcome: "works", message: "The password works." })),
];
