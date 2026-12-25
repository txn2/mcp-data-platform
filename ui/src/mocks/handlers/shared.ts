import { http, HttpResponse } from "msw";

import { mockFullName, mockPersonOf } from "../data/accessPeople";
import { mockDirectoryUsers } from "../data/users";

// What every page of the portal asks for, whatever it shows (#3584): people's
// names, the reader's own views of a list, and taking a change back.

const PORTAL_BASE = "/api/v1/portal";

interface View {
  id: string;
  list: string;
  name: string;
  look: object;
}

let views: View[] = [];
let next = 1;
const undos = new Map<string, () => void>();

const refused = (status: number, detail: string) => HttpResponse.json({ type: "about:blank", title: detail, status, detail }, { status });

/** A ticket for the answer to a change: `restore` runs when the person presses Undo. */
export function mockUndo(restore: () => void) {
  const id = `undo-${next++}`;
  undos.set(id, restore);
  return { id, until: new Date(Date.now() + 10 * 60_000).toISOString() };
}

export const sharedHandlers = [
  http.post(`${PORTAL_BASE}/users/names`, async ({ request }) => {
    const { emails } = (await request.json()) as { emails: string[] };
    const known = mockDirectoryUsers.filter((u) => emails.includes(u.email) && (u.first_name || u.last_name));
    const theirs = emails.flatMap((email) => { const p = mockPersonOf(email); return p && mockFullName(p) ? [[email, mockFullName(p)]] : []; });
    return HttpResponse.json({ names: { ...Object.fromEntries(theirs), ...Object.fromEntries(known.map((u) => [u.email, `${u.first_name} ${u.last_name}`.trim()])) } });
  }),

  http.post(`${PORTAL_BASE}/undo/:id`, ({ params }) => {
    const restore = undos.get(String(params.id));
    if (!restore) return refused(404, "there is nothing to take back any more");
    undos.delete(String(params.id));
    restore();
    return HttpResponse.json({ status: "ok" });
  }),

  http.get(`${PORTAL_BASE}/list-views`, ({ request }) => {
    const list = new URL(request.url).searchParams.get("list");
    return HttpResponse.json({ views: views.filter((v) => v.list === list).sort((a, b) => a.name.localeCompare(b.name)) });
  }),
  http.post(`${PORTAL_BASE}/list-views`, async ({ request }) => {
    const sent = (await request.json()) as Omit<View, "id">;
    if (views.some((v) => v.list === sent.list && v.name.toLowerCase() === sent.name.toLowerCase())) return refused(409, "you already have a view by that name");
    const made = { ...sent, id: `list-view-${next++}` };
    views.push(made);
    return HttpResponse.json(made, { status: 201 });
  }),
  http.patch(`${PORTAL_BASE}/list-views/:id`, async ({ params, request }) => {
    const sent = (await request.json()) as Partial<View>;
    const view = views.find((v) => v.id === params.id);
    if (!view) return refused(404, "you have no such view");
    Object.assign(view, sent);
    return HttpResponse.json(view);
  }),
  http.delete(`${PORTAL_BASE}/list-views/:id`, ({ params }) => {
    views = views.filter((v) => v.id !== params.id);
    return HttpResponse.json({ status: "ok" });
  }),
];
