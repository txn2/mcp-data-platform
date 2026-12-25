import { http, HttpResponse } from "msw";

import type { Question, Submission } from "@/api/automations/submissions";
import { ago, ME, type MockAutomation } from "../../data/automations/store";
import { mockList, mockPlace, type MockList } from "../../serverList";
import { forOwner } from "./one";
import { gone, PORTAL } from "./shared";

// What people sent with a form (#3415). Strangers wrote it, so one of them
// tries a page of their own, a formula and a link.

const QUESTIONS: Question[] = [
  { name: "store", label: "Store", type: "single_choice", now: true, from_version: 1, to_version: 9 },
  { name: "day", label: "Day", type: "date", now: true, from_version: 1, to_version: 9 },
  { name: "opens_at", label: "Opens at", type: "text", now: true, from_version: 1, to_version: 9 },
  { name: "reason", label: "Why does the store close early?", type: "long_text", now: true, from_version: 4, to_version: 9 },
  { name: "bank", label: "Bank account", type: "text", encrypted: true, now: true, from_version: 4, to_version: 9 },
  { name: "plan", label: "Plan of the day", type: "file", now: true, from_version: 2, to_version: 9 },
  { name: "phone", label: "Phone", type: "text", now: false, from_version: 1, to_version: 3 },
];
const STORES = ["North", "South", "Harbor", "Airport", "Old Town"];
const LONG = "The heating of the building is repaired on this day, and the company that does it needs the whole floor. ";
const WROTE = ["Christmas Eve.", LONG.repeat(6), '<img src=x onerror="alert(1)"> <b>free prizes</b> https://example.com/prize', "=HYPERLINK(\"https://example.com\")", "Stocktaking\nand cleaning\n\nWe open again at noon."];

const one = (i: number): Submission => ({
  id: `sub-${String(1000 + i)}`,
  received_at: ago(44 + i * 397),
  version: i > 25 ? 3 : 4,
  by: i % 4 === 0 ? "emily.watson@example.com" : undefined,
  asked: i > 25 ? ["store", "day", "opens_at", "phone"] : ["store", "day", "opens_at", "reason", "bank", "plan"],
  answers: {
    store: STORES[i % 5],
    day: `2026-12-${String(24 + (i % 7)).padStart(2, "0")}`,
    ...(i % 6 !== 5 && { opens_at: `${8 + (i % 3)}:00` }),
    ...(i > 25 ? { phone: "555 0100" } : { reason: WROTE[i % 5], ...(i % 3 === 0 && { plan: [{ name: i % 2 ? "plan-of-the-day.pdf" : "photo.jpg", content_type: i % 2 ? "application/pdf" : "image/jpeg", size: 184_320, uri: "mcp://resources/res-001", resource_id: "res-001", deleted: i % 2 === 1 }] }) }),
  },
  encrypted: i > 25 ? undefined : ["bank"],
});

const SENT = Array.from({ length: 64 }, (_, i) => one(i));
const sentTo = (a: MockAutomation) => (a.id === "au-hours" ? SENT : a.id === "au-longest" ? SENT.slice(0, 3) : []);
const hasForm = (a: MockAutomation) => a.handlers.some((h) => h.type === "form");

const LIST: MockList<Submission> = {
  text: (s) => [s.by, ...Object.values(s.answers).map(String)],
  times: { received: (s) => s.received_at },
  sorts: { received: (a, b) => (a.received_at < b.received_at ? -1 : 1) },
};

const ofForm = (act: (a: MockAutomation, request: Request, params: Record<string, unknown>) => Response | Promise<Response>) => forOwner((a, request, params) => (hasForm(a) ? act(a, request, params) : gone()), 404);

export const submissionHandlers = [
  http.get(`${PORTAL}/scripts/:id/submissions/form`, ofForm((a) => HttpResponse.json({ questions: QUESTIONS, kept_days: a.id === "au-hours" ? 400 : 0, table: "webhook_form_holiday_hours", connection: "store-database", total: sentTo(a).length }))),
  http.get(`${PORTAL}/scripts/:id/submissions/list`, ofForm((a, request) => mockList(request, sentTo(a), LIST, { encrypted: true }))),
  http.get(`${PORTAL}/scripts/:id/submissions/one/:submission`, ofForm((a, request, { submission }) => {
    const item = sentTo(a).find((s) => s.id === submission);
    return item ? HttpResponse.json({ item, place: mockPlace(request, sentTo(a), LIST, item.id) }) : gone();
  })),
  http.post(`${PORTAL}/scripts/:id/submissions/one/:submission/show`, ofForm((_, _request, { submission }) => HttpResponse.json(String(submission).endsWith("3") ? { answers: {}, unreadable: { bank: "key_missing" } } : { answers: { bank: "DE00 1234 5678 9012" } }))),
  http.get(`${PORTAL}/scripts/:id/submissions/file`, ofForm(() => new HttpResponse(`Store,Day\nNorth,2026-12-24\nSent by,${ME}\n`, { headers: { "Content-Type": "text/csv", "Content-Disposition": 'attachment; filename="holiday-hours.csv"' } }))),
];
