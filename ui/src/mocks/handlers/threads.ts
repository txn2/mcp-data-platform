import { http, HttpResponse } from "msw";

import type { Conversation, FullConversation, WaitingConversation } from "@/api/portal/hooks/conversations";
import type { ThreadEvent, ThreadStatus } from "@/api/portal/types";
import { ME, mockThreadChains, mockThreadEvents, mockThreads, type MockThread } from "../data/feedback";
import { mockList, type MockList } from "../serverList";
import { attached } from "../data/discussions";
import { discussionHandlers, keepBefore } from "./discussion";
import { mockUndo } from "./shared";

// Conversations: the lists of the Inbox, one conversation with what can be
// done in it, and the feedback panel of an asset, a collection, a prompt or a
// knowledge page.

const BASE = "/api/v1/portal";
const TOLD_AFTER = 10 * 60_000;

const threads: MockThread[] = mockThreads();
const events: Record<string, ThreadEvent[]> = mockThreadEvents();
let made = 0;

const problem = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });
const missing = () => problem(404, "feedback thread not found");
const find = (id: unknown) => threads.find((t) => t.id === id && !t.deleted_at);
const eventsOf = (id: string) => (events[id] ??= []);
const SAID = ["comment", "rating", "approval", "rejection"];
const said = (id: string) => eventsOf(id).filter((e) => SAID.includes(e.event_type) && !e.deleted_at);
const isOpen = (t: MockThread) => t.status !== "resolved" && t.status !== "wont_fix";
const byAdmin = () => globalThis.localStorage?.getItem("mock-persona") !== "analyst";

function add(t: MockThread, e: Partial<ThreadEvent>): ThreadEvent {
  const event = { id: `${t.id}-n${++made}`, thread_id: t.id, event_type: "comment", author_id: ME, author_email: ME, created_at: new Date().toISOString(), ...e } as ThreadEvent;
  eventsOf(t.id).push(event);
  t.updated_at = event.created_at;
  return event;
}

export function conversationOf(t: MockThread): Conversation {
  const messages = said(t.id);
  return {
    id: t.id, kind: t.kind, status: t.status, must_close: t.requires_resolution && isOpen(t), about: t.about, author_email: t.author_email,
    excerpt: messages[0]?.body, rating: messages[0]?.rating, answers: Math.max(0, messages.length - 1), created_at: t.created_at, last_at: messages[messages.length - 1]?.created_at ?? t.created_at, new: t.unread,
  };
}

/** What a row of the Inbox shows of a conversation without opening it. */
export function waitingConversationOf(t: MockThread): WaitingConversation {
  const all = eventsOf(t.id);
  const messages = said(t.id);
  const others = messages.filter((e) => e.author_email !== ME);
  const named = [...messages].reverse().find((e) => (e.metadata?.["mentions"] as string[] | undefined)?.includes(ME));
  const asked = [...all].reverse().find((e) => e.event_type === "validation_request");
  const reply = others[others.length - 1];
  return {
    ...conversationOf(t),
    said: (named && t.validation_state !== "pending" && !t.requires_resolution ? named : messages[0])?.body,
    newest: all[all.length - 1]?.id,
    reply: reply && reply !== messages[0] ? { by: reply.author_email, at: reply.created_at, said: reply.body ?? "" } : undefined,
    asked: asked && { by: asked.author_email, at: asked.created_at },
    sign_off: t.id === "thr-week" ? { approved: 1, people: 3, missing: ["alex.kim@example.com", "emily.watson@example.com"] } : undefined,
  };
}

export const mockConversations = () => threads.filter((t) => !t.deleted_at);
export const mockNames = (t: MockThread) => eventsOf(t.id).some((e) => !e.deleted_at && (e.metadata?.["mentions"] as string[] | undefined)?.includes(ME));

const newestFirst = (a: Conversation, b: Conversation) => b.last_at.localeCompare(a.last_at);
const yes = (on: boolean) => (on ? ["yes"] : []);
const everyWord = (c: Conversation) => [c.about.name, c.author_email, c.kind, ...said(c.id).flatMap((e) => [e.body, e.author_email])];
const RECENT: MockList<Conversation> = {
  text: everyWord,
  order: newestFirst,
  filters: { new: (c) => yes(c.new), must: (c) => yes(c.must_close), mine: (c) => yes(said(c.id).some((e) => e.author_email === ME)) },
};
const POSTS: MockList<Conversation> = {
  text: everyWord,
  order: newestFirst,
  filters: { open: (c) => yes(c.status !== "resolved" && c.status !== "wont_fix"), must: (c) => yes(c.must_close) },
};
const rows = (general: boolean) => mockConversations().filter((t) => (t.target_type === "standalone") === general).map(conversationOf);

function permissionsOf(t: MockThread) {
  const change_status = byAdmin() || t.author_email === ME;
  return {
    change_status,
    request_validation: change_status && t.author_email !== ME && t.validation_state !== "pending",
    respond_validation: t.author_email === ME && t.validation_state === "pending",
  };
}
const viewOf = (t: MockThread, more: object = {}) => ({ ...t, about: undefined, unread: undefined, permissions: permissionsOf(t), ...more });

/** Refuses a change of somebody who has not seen the newest message of another person. */
function overtaken(t: MockThread, after: string | null | undefined) {
  const all = eventsOf(t.id);
  const at = all.findIndex((e) => e.id === after);
  const newer = at < 0 ? [] : all.slice(at + 1).filter((e) => e.author_email !== ME && !e.deleted_at);
  if (newer.length === 0) return undefined;
  return problem(409, "someone else replied first; your reply was not saved", {
    type: "urn:mcp-data-platform:problem:changed-since", event: newer[newer.length - 1], newest: all[all.length - 1]!.id, thread_status: t.status,
  });
}

/** Puts a conversation back as it was, without what was added to it. */
function wayBack(t: MockThread) {
  const [was, count] = [{ ...t }, eventsOf(t.id).length];
  return () => mockUndo(() => {
    Object.assign(t, was);
    eventsOf(t.id).splice(count);
  });
}

function setStatus(t: MockThread, status: ThreadStatus) {
  const closes = status === "resolved" || status === "wont_fix";
  add(t, { event_type: closes ? "resolution" : "status_change", metadata: { old_status: t.status, new_status: status } });
  t.status = status;
}

const withMeta = (t: MockThread) => {
  const messages = said(t.id);
  return { ...viewOf(t), first_message: messages[0]?.body?.split("\n")[0], event_count: messages.length, last_event_at: messages[messages.length - 1]?.created_at ?? t.updated_at, last_event_type: "comment" };
};
const page = (data: unknown[]) => HttpResponse.json({ data, total: data.length, limit: 50, offset: 0 });
const TARGETS = ["asset_id", "collection_id", "prompt_id", "knowledge_page_id"] as const;

interface Sent {
  body?: string;
  format?: ThreadEvent["format"];
  attachments?: string[];
}

const ofPage = (id: string) => mockConversations().filter((t) => t.knowledge_page_id === id);

export const threadHandlers = [
  ...discussionHandlers((id, event) => (find(id) ? eventsOf(id).find((e) => e.id === event && !e.deleted_at) : undefined), (id) => ofPage(id).flatMap((t) => eventsOf(t.id))),
  http.get(`${BASE}/threads/list`, ({ request }) => mockList(request, rows(false), RECENT)),
  http.get(`${BASE}/threads/general`, ({ request }) => mockList(request, rows(true), POSTS)),
  http.get(`${BASE}/threads/general/alike`, ({ request }) => {
    const words = (new URL(request.url).searchParams.get("text") ?? "").toLowerCase().split(/\W+/).filter((w) => w.length > 3);
    const near = (c: Conversation) => words.filter((w) => c.excerpt?.toLowerCase().includes(w)).length;
    return HttpResponse.json({ items: rows(true).filter((c) => near(c) > 1).sort((a, b) => near(b) - near(a)).slice(0, 3) });
  }),
  http.get(`${BASE}/feedback/general`, () => HttpResponse.json({ reaches_someone: true })),

  http.get(`${BASE}/threads/counts`, ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const field = `${asked.get("target_type")}_id` as (typeof TARGETS)[number];
    const ids = (asked.get("ids") ?? "").split(",").filter(Boolean);
    const open = mockConversations().filter((t) => t.status === "open");
    return HttpResponse.json(Object.fromEntries(ids.map((id) => [id, open.filter((t) => t[field] === id).length] as const).filter(([, n]) => n > 0)));
  }),
  http.get(`${BASE}/threads`, ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const field = TARGETS.find((f) => asked.get(f));
    const [status, kind] = [asked.get("status"), asked.get("kind")];
    return page(mockConversations()
      .filter((t) => (field ? t[field] === asked.get(field) : asked.get("target_type") === "standalone" && t.target_type === "standalone"))
      .filter((t) => (!status || t.status === status) && (!kind || t.kind === kind))
      .map(withMeta));
  }),
  http.post(`${BASE}/threads`, async ({ request }) => {
    const { body, rating, format, attachments, ...sent } = (await request.json()) as Partial<MockThread> & Sent & { rating?: number };
    if (!body?.trim() && !rating && !attachments?.length) return problem(400, "a message is required");
    const now = new Date().toISOString();
    const type = sent.target_type ?? "standalone";
    const field = TARGETS.find((f) => sent[f]);
    const t = { status: "open", requires_resolution: false, validation_state: "none", ...sent, id: `thr-new-${++made}`, author_id: ME, author_email: ME, created_at: now, updated_at: now, unread: false, about: { type, id: field && sent[field], name: undefined } } as MockThread;
    threads.unshift(t);
    add(t, { body, rating, format, files: attached(attachments) });
    return HttpResponse.json(viewOf(t), { status: 201 });
  }),

  http.get(`${BASE}/threads/of-page`, ({ request }) => {
    const url = new URL(request.url);
    const [page, per] = [Number(url.searchParams.get("page") ?? 1), Number(url.searchParams.get("per_page") ?? 50)];
    const here = ofPage(url.searchParams.get("knowledge_page_id") ?? "").map((t) => ({ id: t.id, kind: t.kind, status: t.status, excerpt: conversationOf(t).excerpt, events: eventsOf(t.id), last: conversationOf(t).last_at }));
    here.sort((a, b) => Date.parse(b.last) - Date.parse(a.last));
    return HttpResponse.json({ items: here.slice((page - 1) * per, page * per), total: here.length, all: here.length, page, per_page: per });
  }),
  http.get(`${BASE}/threads/:id/conversation`, ({ params }) => {
    const t = find(params.id);
    if (!t) return missing();
    const whole: FullConversation = { ...conversationOf(t), events: eventsOf(t.id) };
    return HttpResponse.json(whole);
  }),
  http.post(`${BASE}/threads/:id/read`, ({ params }) => {
    const t = find(params.id);
    if (!t) return missing();
    t.unread = false;
    return HttpResponse.json({ status: "ok" });
  }),
  http.get(`${BASE}/threads/:id/events`, ({ params }) => HttpResponse.json({ data: eventsOf(String(params.id)) })),
  http.get(`${BASE}/threads/:id/chain`, ({ params }) => HttpResponse.json(mockThreadChains[String(params.id)] ?? { thread_id: params.id, insight_id: "", changesets: [] })),

  http.post(`${BASE}/threads/:id/insight`, ({ params }) => {
    const t = find(params.id);
    if (!t) return missing();
    t.insight_id = `mem-mock-${++made}`;
    t.status = "resolved";
    add(t, { event_type: "insight_linked", metadata: { insight_id: t.insight_id } });
    return HttpResponse.json({ insight_id: t.insight_id, status: "pending", linked: true }, { status: 201 });
  }),
  http.post(`${BASE}/threads/:id/validation-request`, ({ params, request }) => {
    const t = find(params.id);
    if (!t) return missing();
    const late = overtaken(t, new URL(request.url).searchParams.get("after"));
    if (late) return late;
    const back = wayBack(t);
    t.validation_state = "pending";
    add(t, { event_type: "validation_request" });
    return HttpResponse.json(viewOf(t, { undo: back() }));
  }),
  http.post(`${BASE}/threads/:id/validation`, async ({ params, request }) => {
    const t = find(params.id);
    if (!t) return missing();
    if (t.validation_state !== "pending") return problem(409, "nobody waits for an answer in this thread any more");
    const { result, reason } = (await request.json()) as { result: "validated" | "disputed"; reason?: string };
    const back = wayBack(t);
    t.validation_state = result;
    t.status = result === "disputed" ? "open" : "resolved";
    add(t, { event_type: "validation_result", body: reason, metadata: { result } });
    return HttpResponse.json(viewOf(t, result === "validated" ? { undo: back() } : {}));
  }),

  http.post(`${BASE}/threads/:id/events`, async ({ params, request }) => {
    const t = find(params.id);
    if (!t) return missing();
    const { after, attachments, ...sent } = (await request.json()) as Partial<ThreadEvent> & Sent & { after?: string };
    const late = overtaken(t, after);
    if (late) return late;
    if (t.about.gone) return problem(409, "what this thread is about was deleted");
    return HttpResponse.json({ ...add(t, { ...sent, files: attached(attachments) }), thread_status: t.status }, { status: 201 });
  }),
  http.patch(`${BASE}/threads/:id/events/:event`, async ({ params, request }) => {
    const e = eventsOf(String(params.id)).find((x) => x.id === params.event);
    if (!e) return problem(404, "message not found");
    if (!SAID.includes(e.event_type)) return problem(409, "only comment and reply text can be edited or deleted");
    const { body, attachments = [] } = (await request.json()) as { body: string; attachments?: string[] };
    const based = request.headers.get("If-Match")?.replace(/"/g, "");
    if (based && based !== (e.version ?? "")) return problem(409, "this was changed since you opened it", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: e.author_email, latest_version: e.version });
    keepBefore(e);
    const files = [...(e.files ?? []), ...(attached(attachments) ?? [])];
    return HttpResponse.json(Object.assign(e, { body, files, version: String(Date.now()), edited_at: new Date().toISOString() }));
  }),
  http.delete(`${BASE}/threads/:id/events/:event`, ({ params }) => {
    const t = find(params.id);
    const e = t && eventsOf(t.id).find((x) => x.id === params.event);
    if (!t || !e) return problem(404, "message not found");
    const was = { ...e };
    Object.assign(e, { body: undefined, metadata: undefined, reactions: undefined, files_kept: e.files?.length || undefined, files: undefined, deleted_at: new Date().toISOString() });
    const last = said(t.id).length === 0;
    if (last) t.deleted_at = e.deleted_at;
    const undo = mockUndo(() => { Object.assign(e, was, { deleted_at: undefined, files_kept: undefined }); if (last) t.deleted_at = undefined; });
    return HttpResponse.json({ event_id: e.id, deleted: true, thread_deleted: last, undo });
  }),
  http.post(`${BASE}/threads/:id/events/:event/undo`, ({ params }) => {
    const t = find(params.id);
    const e = t && eventsOf(t.id).find((x) => x.id === params.event);
    if (!t || !e) return problem(404, "message not found");
    if (e.event_type !== "status_change" && e.event_type !== "resolution") return problem(409, "only a status change can be undone");
    t.status = (e.metadata?.["old_status"] as ThreadStatus | undefined) ?? "open";
    events[t.id] = eventsOf(t.id).filter((x) => x !== e);
    return HttpResponse.json({ thread_id: t.id, status: t.status });
  }),

  http.get(`${BASE}/threads/:id`, ({ params }) => {
    const t = find(params.id);
    return t ? HttpResponse.json(viewOf(t)) : missing();
  }),
  http.patch(`${BASE}/threads/:id`, async ({ params, request }) => {
    const t = find(params.id);
    if (!t) return missing();
    const { status, requires_resolution, visibility, after } = (await request.json()) as Partial<MockThread> & { after?: string };
    const late = overtaken(t, after);
    if (late) return late;
    const back = wayBack(t);
    if (typeof requires_resolution === "boolean") t.requires_resolution = requires_resolution;
    if (visibility) t.visibility = visibility;
    if (!status || status === t.status) return HttpResponse.json(viewOf(t));
    setStatus(t, status);
    const status_notice = { author: t.author_email !== ME, others: 1, at: new Date(Date.now() + TOLD_AFTER).toISOString() };
    return HttpResponse.json(viewOf(t, { status_notice, undo: back() }));
  }),
  http.delete(`${BASE}/threads/:id`, ({ params }) => {
    const t = find(params.id);
    if (!t) return missing();
    t.deleted_at = new Date().toISOString();
    return HttpResponse.json({ status: "deleted", undo: mockUndo(() => { t.deleted_at = undefined; }) });
  }),
];
