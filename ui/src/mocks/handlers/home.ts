import { http, HttpResponse } from "msw";

import type { HomeArrangement } from "@/api/portal/hooks/home";
import { WIDGETS, type Placed } from "@/pages/home/widgets/contract";
import { problem } from "./answers";

// How the person arranged Home (#3650). It is kept in the browser, so that a
// page loaded again shows what was saved, as with the real server.

const PATH = "/api/v1/portal/me/home";
const KEPT = "mock-home";
const NONE = { version: 0, widgets: [] as Placed[] };

const kept = () => JSON.parse(localStorage.getItem(KEPT) ?? "null") as (HomeArrangement & { last: number }) | null;
const now = () => {
  const k = kept();
  return k?.widgets ? { version: k.version, widgets: k.widgets } : NONE;
};
const keep = (widgets: Placed[] | null) => {
  const last = (kept()?.last ?? 0) + 1;
  localStorage.setItem(KEPT, JSON.stringify({ version: last, widgets, last }));
  return HttpResponse.json(now());
};
const older = () => problem(409, "Home was changed in another window. Load it again to see the change.");

/** What the server refuses: a widget, a setting or a place that does not exist. */
function wrong(widgets: Placed[]): string {
  if (widgets.length > 24) return "home has at most 24 widgets";
  for (const w of widgets) {
    const spec = WIDGETS.find((s) => s.kind === w.kind);
    if (!spec) return `there is no widget of the kind "${w.kind}"`;
    if (w.column < 0 || w.column + w.width > 6) return `the widget ${w.kind} does not fit`;
    const unknown = Object.keys(w.settings ?? {}).find((key) => !spec.settings.some((s) => s.key === key));
    if (unknown) return `the widget ${w.kind} has no setting "${unknown}"`;
  }
  return "";
}

export const homeHandlers = [
  http.get(PATH, () => HttpResponse.json(now())),
  http.put(PATH, async ({ request }) => {
    const sent = (await request.json()) as { version: number; widgets: Placed[] };
    const why = wrong(sent.widgets);
    if (why) return problem(400, why);
    return sent.version === now().version ? keep(sent.widgets) : older();
  }),
  http.delete(PATH, ({ request }) => (Number(new URL(request.url).searchParams.get("version")) === now().version ? keep(null) : older())),
];
