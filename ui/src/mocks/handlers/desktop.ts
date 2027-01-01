import { http, HttpResponse } from "msw";

import type { AlertSettings, DesktopDevice } from "@/api/portal/hooks/desktop";
import { problem } from "./answers";
import { kept, mockDesktop, mockSignIn } from "../data/desktopStore";

// The desktop app (#3720): a person's computers, what alerts them, and the
// confirmation of a sign-in. The switches are listed in ../data/desktopStore.

const BASE = "/api/v1/portal/desktop";
const PEOPLE = "/api/v1/admin/people";
const SIGN_IN = "/portal/auth/desktop";

const failing = () => (kept("mock-devices") === "failed" ? problem(500, "the devices could not be read") : undefined);
const gone = () => problem(404, "This computer was already removed.");
const nothing = () => new HttpResponse(null, { status: 204 });
const without = (devices: DesktopDevice[], id: unknown) => devices.filter((d) => d.id !== id);

export const desktopHandlers = [
  http.get(`${BASE}/devices`, () => failing() ?? HttpResponse.json({ devices: mockDesktop.mine })),
  http.delete(`${BASE}/devices/:id`, ({ params }) => {
    const left = without(mockDesktop.mine, params.id);
    if (left.length === mockDesktop.mine.length) return gone();
    mockDesktop.mine = left;
    return nothing();
  }),

  http.get(`${PEOPLE}/:email/devices`, ({ params }) => failing() ?? HttpResponse.json({ devices: mockDesktop.theirs[String(params.email)] ?? [] })),
  http.delete(`${PEOPLE}/:email/devices/:id`, ({ params }) => {
    const email = String(params.email);
    const before = mockDesktop.theirs[email] ?? [];
    const left = without(before, params.id);
    if (left.length === before.length) return gone();
    mockDesktop.theirs = { ...mockDesktop.theirs, [email]: left };
    return nothing();
  }),

  // No stream here: a test that waits until the page is done would wait for its end.
  http.get("/api/v1/portal/live", () => (kept("mock-live") === "lost" ? problem(503, "this replica is stopping") : nothing())),

  http.get(`${BASE}/alerts`, () => HttpResponse.json(mockDesktop.alerts)),
  http.put(`${BASE}/alerts`, async ({ request }) => {
    mockDesktop.alerts = { ...mockDesktop.alerts, ...((await request.json()) as Partial<AlertSettings>) };
    return HttpResponse.json(mockDesktop.alerts);
  }),
  // The app counts as open on a computer that used it within the last hour.
  http.post(`${BASE}/alerts/test`, () => HttpResponse.json({ sent_to: mockDesktop.mine.filter((d) => Date.now() - Date.parse(d.last_used_at) < 3_600_000).map((d) => d.name) })),

  http.get(`${SIGN_IN}/request`, () => HttpResponse.json(mockSignIn())),
  http.post(`${SIGN_IN}/confirm`, () => HttpResponse.json({ open: `plexara://auth?v=1&url=${encodeURIComponent(window.location.origin)}&state=example-state&code=example-code`, seconds: 60 })),
  http.post(`${SIGN_IN}/cancel`, nothing),
];
