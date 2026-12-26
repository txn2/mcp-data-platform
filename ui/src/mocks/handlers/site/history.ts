import { http } from "msw";

import type { SiteEvent } from "@/api/sites/history";
import { manages, openEnvironments, releaseOf, type MockSite } from "../../data/siteStore";
import { mockList, type MockList } from "../../serverList";
import { forSite, SITES_BASE } from "./about";

// What happened to a site (#3398): its releases and moves, and the changes of
// access, domains and settings.

const LIST: MockList<SiteEvent> = {
  text: () => [],
  filters: { kind: (e) => [e.kind], environment: (e) => e.environments, person: (e) => [e.by, e.approved_by] },
  times: { at: (e) => e.at },
  sorts: { at: (a, b) => a.at.localeCompare(b.at) },
  order: (a, b) => b.at.localeCompare(a.at),
};

function eventsOf(s: MockSite): SiteEvent[] {
  const moves = s.moves.map((m): SiteEvent => ({ id: `d${m.id}`, kind: "releases", action: m.action, environments: [m.environment], by: m.by, by_agent: m.byAgent ?? false, removed: false, at: m.at, from_release: m.from || undefined, to_release: m.to, note: releaseOf(s, m.to)?.note }));
  const all = [...moves, ...s.events];
  if (manages(s)) return all;
  const open = openEnvironments(s).map((e) => e.name);
  return all.filter((e) => e.kind !== "access" && !e.removed && (e.environments.length === 0 || e.environments.some((n) => open.includes(n))));
}

export const siteHistoryHandlers = [http.get(`${SITES_BASE}/:site/history/list`, forSite("open", (s, request) => mockList(request, eventsOf(s), LIST)))];
