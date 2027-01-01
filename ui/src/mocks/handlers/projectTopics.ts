import { http, HttpResponse } from "msw";

import type { NewTopic, Topic, TopicChange, TopicNews } from "@/api/portal/hooks/projectTopics";
import type { ReactionKind, ThreadEvent } from "@/api/portal/types";
import { attached, filesOfEvents, placeOfPage } from "../data/discussions";
import { ME, store } from "../data/projectStore";
import { asked, dropTopic, keepTopic, leadsIn, message, news, tagsIn, topicNamed, topicPage, topicRow, topicsOf, type StoredTopic } from "../data/topicStore";
import { mockList, type MockList } from "../serverList";
import { keepBefore } from "./discussion";
import { noProject, peopleOf, problem } from "./projectLists";
import { mockUndo } from "./shared";

// The Discussions of a project as the server will answer them (#3597). The
// messages of a topic are changed by the routes of every thread: those handlers
// come first and leave a thread that is no topic to the next one.

const PORTAL = "/api/v1/portal";
const TOPICS = `${PORTAL}/projects/:id/topics`;
const EVENTS = `${PORTAL}/threads/:id/events`;

const noTopic = () => problem(404, "no topic by that id in this project");
const lastAt = (t: Topic) => t.last?.at ?? t.started.at;
const showsOf = (t: Topic) => [t.closed ? "closed" : "open", ...(t.new ? ["new"] : []), ...(t.started.email === ME ? ["mine"] : [])];
const everyWord = (t: Topic) => [t.title, ...t.tags, ...(topicNamed(t.id)?.events ?? []).map((e) => e.body)];

const LIST: MockList<Topic> = {
  text: everyWord,
  filters: { show: showsOf, tag: (t) => t.tags },
  order: (a, b) => Number(b.pinned) - Number(a.pinned) || lastAt(b).localeCompare(lastAt(a)),
};

let made = 0;
const here = (project: unknown, id: unknown) => topicsOf(String(project)).find((t) => t.id === id);

function add(t: StoredTopic, { body = "", attachments, ...more }: Partial<ThreadEvent> & { attachments?: string[] }): ThreadEvent {
  const event = message(t.id, `n${++made}`, [ME, 0, body, { files: attached(attachments), ...more }]);
  t.events = [...t.events, event];
  return event;
}

/** Changes a topic and keeps how it was, for Undo. */
function change(t: StoredTopic, { closed, answer, ...more }: TopicChange) {
  const was = { ...t };
  Object.assign(t, more);
  if (answer !== undefined) t.answer = answer ?? undefined;
  if (closed !== undefined) {
    t.closed = closed ? { email: ME, at: new Date().toISOString() } : undefined;
    add(t, { event_type: closed ? "resolution" : "status_change" });
  }
  return mockUndo(() => void Object.assign(t, { answer: undefined, closed: undefined }, was));
}

/** The people who are told of a new topic. */
function followingOf(project: string) {
  const leads = peopleOf(store.get(project)!).filter((p) => p.role === "lead" && p.email !== ME);
  return { news: news.get(project) ?? (leadsIn(project) ? "all" : "mine"), others: leads.length + 2 };
}

const messageHandlers = [
  http.get(`${PORTAL}/threads/of-page/files`, ({ request }) => {
    const project = new URL(request.url).searchParams.get("project_id");
    if (!project) return undefined;
    const place = placeOfPage(`project:${project}`)!;
    return HttpResponse.json({ files: filesOfEvents(topicsOf(project).flatMap((t) => t.events)), project_id: project, folder: place.folder, work_key: place.key, leads: leadsIn(project) });
  }),
  http.post(`${PORTAL}/threads/:id/read`, ({ params }) => {
    const t = topicNamed(params.id);
    if (!t) return undefined;
    t.unread = false;
    return HttpResponse.json({ status: "ok" });
  }),
  http.post(EVENTS, async ({ params, request }) => {
    const t = topicNamed(params.id);
    if (!t) return undefined;
    if (t.closed) return problem(409, "this topic is closed");
    return HttpResponse.json(add(t, (await request.json()) as Partial<ThreadEvent>), { status: 201 });
  }),
  http.patch(`${EVENTS}/:event`, async ({ params, request }) => {
    const e = topicNamed(params.id)?.events.find((x) => x.id === params.event);
    if (!e) return undefined;
    const { body, attachments } = (await request.json()) as { body: string; attachments?: string[] };
    keepBefore(e);
    return HttpResponse.json(Object.assign(e, { body, files: [...(e.files ?? []), ...(attached(attachments) ?? [])], version: String(Date.now()), edited_at: new Date().toISOString() }));
  }),
  http.delete(`${EVENTS}/:event`, ({ params }) => {
    const t = topicNamed(params.id);
    if (!t) return undefined;
    const was = t.events;
    t.events = was.filter((e) => e.id !== params.event);
    return HttpResponse.json({ event_id: params.event, deleted: true, thread_deleted: false, undo: mockUndo(() => { t.events = was; }) });
  }),
  http.put(`${EVENTS}/:event/reaction`, async ({ params, request }) => {
    const e = topicNamed(params.id)?.events.find((x) => x.id === params.event);
    if (!e) return undefined;
    const { reaction, on } = (await request.json()) as { reaction: ReactionKind; on: boolean };
    const given = new Map((e.reactions ?? []).map((r) => [r.reaction, r.by.filter((b) => r.reaction !== reaction || b !== ME)]));
    if (on) given.set(reaction, [...(given.get(reaction) ?? []), ME]);
    e.reactions = [...given].filter(([, by]) => by.length > 0).map(([r, by]) => ({ reaction: r, by }));
    return HttpResponse.json({ reactions: e.reactions });
  }),
];

export const projectTopicHandlers = [
  ...messageHandlers,
  http.get(`${TOPICS}/list`, ({ params, request }) => {
    if (!store.has(String(params.id))) return noProject();
    if (asked() === "fail") return problem(503, "the topics could not be read");
    return mockList(request, topicsOf(String(params.id)).map(topicRow), LIST);
  }),
  http.get(`${TOPICS}/tags`, ({ params }) => HttpResponse.json({ tags: tagsIn(String(params.id)) })),
  http.get(`${TOPICS}/following`, ({ params }) => HttpResponse.json(followingOf(String(params.id)))),
  http.put(`${TOPICS}/following`, async ({ params, request }) => {
    news.set(String(params.id), ((await request.json()) as { news: TopicNews }).news);
    return HttpResponse.json(followingOf(String(params.id)));
  }),
  http.post(TOPICS, async ({ params, request }) => {
    const { title, body, tags, attachments } = (await request.json()) as NewTopic;
    if (!title?.trim()) return problem(400, "a topic needs a title");
    const t: StoredTopic = { id: `tpc-new-${++made}`, project: String(params.id), title: title.trim(), tags, pinned: false, unread: false, assistant: false, work: [], events: [] };
    add(t, { body, attachments });
    keepTopic(t);
    return HttpResponse.json(topicRow(t), { status: 201 });
  }),
  http.get(`${TOPICS}/:topic`, ({ params }) => {
    const t = here(params.id, params.topic);
    return t ? HttpResponse.json(topicPage(t)) : noTopic();
  }),
  http.patch(`${TOPICS}/:topic`, async ({ params, request }) => {
    const t = here(params.id, params.topic);
    if (!t) return noTopic();
    return HttpResponse.json({ undo: change(t, (await request.json()) as TopicChange) });
  }),
  http.delete(`${TOPICS}/:topic`, ({ params }) => {
    const t = here(params.id, params.topic);
    if (!t) return noTopic();
    dropTopic(t);
    return HttpResponse.json({ undo: mockUndo(() => keepTopic(t)) });
  }),
  http.put(`${TOPICS}/:topic/work/:reference`, async ({ params, request }) => {
    const t = here(params.id, params.topic);
    if (!t) return noTopic();
    t.work = [...t.work, { reference: String(params.reference), event: ((await request.json()) as { event: string }).event }];
    return new HttpResponse(null, { status: 204 });
  }),
];
