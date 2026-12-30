import { http, HttpResponse } from "msw";

import type { ReactionKind, ThreadEvent } from "@/api/portal/types";
import { ME, roleOf, store } from "../data/projectStore";
import { filesOfEvents, follow, followersOf, placeOfPage } from "../data/discussions";

// What a discussion has besides its messages: its files, who follows it,
// reactions, and what a message said before (#3595, #3596).

const OF_PAGE = "/api/v1/portal/threads/of-page";
const EVENT = "/api/v1/portal/threads/:id/events/:event";

const missing = () => HttpResponse.json({ type: "about:blank", title: "not found", status: 404, detail: "not found" }, { status: 404 });
const before = new Map<string, { body: string; until: string }[]>();

/** Keeps what a message said before it is changed. */
export function keepBefore(e: ThreadEvent) {
  before.set(e.id, [{ body: e.body ?? "", until: new Date().toISOString() }, ...(before.get(e.id) ?? [])]);
}

export const discussionHandlers = (find: (thread: string, event: string) => ThreadEvent | undefined, eventsOfPage: (page: string) => ThreadEvent[]) => {
  const pageOf = (request: Request) => new URL(request.url).searchParams.get("knowledge_page_id") ?? "";
  const following = (page: string) => followersOf(page, eventsOfPage(page).filter((e) => e.event_type === "comment" && !e.deleted_at).map((e) => e.author_email));
  return [
    http.get(`${OF_PAGE}/files`, ({ request }) => {
      const page = pageOf(request);
      const place = placeOfPage(page);
      if (!place) return missing();
      const role = roleOf(store.get(place.project)!);
      return HttpResponse.json({ files: filesOfEvents(eventsOfPage(page).filter((e) => !e.deleted_at)), project_id: place.project, folder: place.folder, work_key: place.key, leads: role === "lead" || !role });
    }),
    http.get(`${OF_PAGE}/following`, ({ request }) => HttpResponse.json(following(pageOf(request)))),
    http.put(`${OF_PAGE}/following`, async ({ request }) => {
      follow(pageOf(request), ((await request.json()) as { following: boolean }).following);
      return HttpResponse.json(following(pageOf(request)));
    }),
    http.get(`${EVENT}/revisions`, ({ params }) => HttpResponse.json({ revisions: before.get(String(params.event)) ?? [] })),
    http.put(`${EVENT}/reaction`, async ({ params, request }) => {
      const e = find(String(params.id), String(params.event));
      if (!e) return missing();
      const { reaction, on } = (await request.json()) as { reaction: ReactionKind; on: boolean };
      const others = (e.reactions ?? []).map((r) => (r.reaction === reaction ? { ...r, by: r.by.filter((b) => b !== ME) } : r)).filter((r) => r.by.length > 0);
      const had = others.find((r) => r.reaction === reaction);
      if (on && had) had.by.push(ME);
      else if (on) others.push({ reaction, by: [ME] });
      e.reactions = others;
      return HttpResponse.json({ reactions: others });
    }),
  ];
};
