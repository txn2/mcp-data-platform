import { delay, http, HttpResponse } from "msw";

import type { AlertLevel, ChatFile, NewChatMessage } from "@/api/portal/chatTypes";
import type { ReactionKind } from "@/api/portal/types";
import { inOneLine } from "@/components/discussion/strands";
import { asked, chatNamed, chatRow, chatRows, chatWith, contentOf, everybodyIn, keepChat, messageOf, personOf, say, touched, uploads, WHY_OFF, writersIn, type StoredChat, type StoredMessage } from "../data/chatStore";
import { ME } from "../data/projectStore";
import { problem } from "./projectLists";

// The chats as the server will answer them (#3602, #3603): the contract of the
// routes is the one that internal/chat/chatapi holds.

const CHATS = "/api/v1/portal/chats";
const ONE = `${CHATS}/:id`;
const MESSAGE = `${ONE}/messages/:message`;
const PAGE = 50;
const MOST_PEOPLE = 8;
const MOST_HITS = 50;

const noChat = () => problem(404, "no chat by that id that you are in");
const noMessage = () => problem(404, "no message by that id in this chat");
const unread = () => problem(503, "the messages could not be read");
const done = () => new HttpResponse(null, { status: 204 });
const body = async <T>(request: Request) => (await request.json()) as T;

type Params = Record<string, unknown>;
const chatOf = (params: Params) => chatNamed(params["id"]);
const found = (params: Params) => {
  const c = chatOf(params);
  return { c, m: c?.messages.find((x) => x.id === params["message"]) };
};

/** A part of the messages that are no reply, and whether there are more on either side. */
function page(c: StoredChat, url: URL) {
  const top = c.messages.filter((m) => !m.reply_to);
  const limit = Number(url.searchParams.get("limit")) || PAGE;
  const [before, after, around] = ["before", "after", "around"].map((k) => url.searchParams.get(k));
  let from = Math.max(0, top.length - limit);
  let to = top.length;
  if (before) {
    to = top.filter((m) => m.seq < Number(before)).length;
    from = Math.max(0, to - limit);
  } else if (after) {
    from = top.filter((m) => m.seq <= Number(after)).length;
    to = Math.min(top.length, from + limit);
  } else if (around) {
    const named = c.messages.find((m) => m.id === around);
    const at = top.findIndex((m) => m.id === (named?.reply_to ?? around));
    if (at < 0) return undefined;
    from = Math.max(0, at - Math.floor(limit / 2));
    to = Math.min(top.length, from + limit);
  }
  return { messages: top.slice(from, to).map((m) => messageOf(c, m)), earlier: from > 0, later: to < top.length, change: c.change };
}

const asMention = (email: string) => `@${email.replace("@", "(")})`;

/** The words around what was searched for. */
function excerptOf(text: string, q: string) {
  const all = inOneLine(text);
  const at = Math.max(0, all.toLowerCase().indexOf(q) - 24);
  return `${at > 0 ? "…" : ""}${all.slice(at, at + 160)}`;
}

const reading = [
  http.get(CHATS, () => (asked() === "list-failed" ? problem(503, "the chats could not be read") : HttpResponse.json({ chats: chatRows(), direct: asked() === "off" ? { on: false, why: WHY_OFF } : { on: true } }))),
  http.get(`${CHATS}/unread`, () => HttpResponse.json({ unread: chatRows().filter((c) => c.level !== "none").reduce((n, c) => n + c.unread, 0) })),
  http.get(`${CHATS}/search`, ({ request }) => {
    const params = new URL(request.url).searchParams;
    const q = (params.get("q") ?? "").trim().toLowerCase();
    if (q.length < 2) return problem(400, "Type at least two letters.");
    const hits = chatRows().filter((row) => !params.get("chat") || row.id === params.get("chat")).flatMap((row) => {
      const c = chatNamed(row.id)!;
      const { last: _last, ...chat } = row;
      return c.messages.filter((m) => !m.deleted && inOneLine(m.text).toLowerCase().includes(q)).map((m) => ({ chat, message: messageOf(c, m), excerpt: excerptOf(m.text, q) }));
    }).sort((a, b) => b.message.at.localeCompare(a.message.at));
    return HttpResponse.json({ messages: hits.slice(0, MOST_HITS), more: hits.length > MOST_HITS });
  }),
  http.get(ONE, ({ params }) => {
    const c = chatOf(params);
    return c ? HttpResponse.json(chatRow(c)) : noChat();
  }),
  http.get(`${ONE}/messages`, ({ params, request }) => {
    const c = chatOf(params);
    if (!c) return noChat();
    if (asked() === "failed") return unread();
    const part = page(c, new URL(request.url));
    return part ? HttpResponse.json(part) : noMessage();
  }),
  http.get(`${ONE}/changes`, ({ params, request }) => {
    const c = chatOf(params);
    if (!c) return noChat();
    if (asked() === "failed") return unread();
    const since = Number(new URL(request.url).searchParams.get("since"));
    return HttpResponse.json({ messages: c.messages.filter((m) => m.change > since).sort((a, b) => a.change - b.change).map((m) => messageOf(c, m)), again: false, change: c.change });
  }),
  http.get(`${ONE}/replies`, ({ params, request }) => {
    const c = chatOf(params);
    if (!c) return noChat();
    const after = Number(new URL(request.url).searchParams.get("after"));
    const mine = new Set(c.messages.filter((m) => m.by.email === ME).map((m) => m.reply_to ?? m.id));
    const forMe = (m: StoredMessage) => c.level === "all" || mine.has(m.reply_to!) || m.text.includes(asMention(ME));
    return HttpResponse.json({ replies: c.messages.filter((m) => m.reply_to && !m.deleted && m.by.email !== ME && m.seq > after && forMe(m)).map((m) => ({ thread: m.reply_to, message: m.id, seq: m.seq })).reverse() });
  }),
  http.get(`${MESSAGE}/thread`, ({ params }) => {
    const { c, m } = found(params);
    if (!c || !m) return noMessage();
    return HttpResponse.json({ message: messageOf(c, m), replies: c.messages.filter((r) => r.reply_to === m.id).map((r) => messageOf(c, r)) });
  }),
  http.get(`${ONE}/about`, ({ params }) => {
    const c = chatOf(params);
    if (!c) return noChat();
    const there = c.messages.filter((m) => !m.deleted);
    const files = there.flatMap((m) => m.files.map((f) => ({ ...f, at: m.at, by: m.by, message: m.id }))).reverse();
    return HttpResponse.json({ people: everybodyIn(c), files, work: [...new Set(there.flatMap((m) => m.text.match(/\b[A-Z]{2,6}-\d+\b/g) ?? []))], ...(asked() === "kept" && { kept_days: 90 }) });
  }),
  http.get(`${ONE}/writing`, ({ params }) => HttpResponse.json({ people: writersIn(params["id"]) })),
  http.get(`${ONE}/files/:file`, ({ params }) => {
    const file = chatOf(params)?.messages.flatMap((m) => m.files).find((f) => f.id === params["file"]);
    const kept = uploads.get(String(params["file"]))?.content;
    if (!file) return problem(404, "no file by that id in this chat");
    return new HttpResponse(kept ?? contentOf(file) ?? "", { headers: { "Content-Type": file.type, ...(!file.picture && { "Content-Disposition": "attachment" }) } });
  }),
];

/** Why a message is not taken, as a sentence for the person who wrote it. */
function refusal(c: StoredChat, sent: NewChatMessage) {
  const { can, why_not } = chatRow(c);
  if (!can.write) return problem(409, why_not === "archived" ? "This project is archived, and nobody can write in its chat." : "Nobody else is in this chat any longer.");
  if (asked() === "refused") return problem(400, "A file of this message is no longer there. Attach it again.");
  return sent.text.trim() || sent.files?.length ? undefined : problem(400, "Write something, or attach a file.");
}

const writing = [
  http.post(CHATS, async ({ request }) => {
    if (asked() === "off") return problem(403, WHY_OFF);
    const people = [...new Set((await body<{ people: string[] }>(request)).people.map((p) => p.toLowerCase()).filter((p) => p !== ME))];
    if (people.length === 0) return problem(400, "Choose who to write to.");
    if (people.length >= MOST_PEOPLE) return problem(400, `At most ${MOST_PEOPLE} people can be in a chat.`);
    return HttpResponse.json(chatRow(chatWith(people)), { status: 201 });
  }),
  http.post(`${ONE}/messages`, async ({ params, request }) => {
    const c = chatOf(params);
    if (!c) return noChat();
    if (asked() === "waiting") return HttpResponse.error();
    const sent = await body<NewChatMessage>(request);
    const same = c.messages.find((m) => m.key === sent.key);
    if (same) return HttpResponse.json(messageOf(c, same));
    const no = refusal(c, sent);
    if (no) return no;
    const files = (sent.files ?? []).flatMap((id) => uploads.get(id)?.file ?? []);
    return HttpResponse.json(messageOf(c, say(c, { text: sent.text, files, key: sent.key, ...(sent.reply_to && { reply_to: sent.reply_to }) })), { status: 201 });
  }),
  http.patch(MESSAGE, async ({ params, request }) => change(params, async (m) => {
    m.text = (await body<{ text: string }>(request)).text;
    m.edited_at = new Date().toISOString();
  })),
  http.delete(MESSAGE, ({ params }) => change(params, (m) => void Object.assign(m, { text: "", files: [], reactions: [], deleted: { at: new Date().toISOString(), by: personOf(ME) } }))),
  http.put(`${MESSAGE}/reaction`, async ({ params, request }) => {
    const { c, m } = found(params);
    if (!c || !m) return noMessage();
    const { reaction, on } = await body<{ reaction: ReactionKind; on: boolean }>(request);
    const has = m.reactions.some((r) => r.reaction === reaction);
    const all = has ? m.reactions : [...m.reactions, { reaction, by: [] }];
    m.reactions = all.map((r) => (r.reaction === reaction ? { ...r, by: [...r.by.filter((b) => b !== ME), ...(on ? [ME] : [])] } : r)).filter((r) => r.by.length > 0);
    touched(c, m);
    return HttpResponse.json({ reactions: m.reactions });
  }),
  http.put(`${ONE}/read`, async ({ params, request }) => {
    const c = chatOf(params);
    if (!c) return noChat();
    c.read = (await body<{ seq: number }>(request)).seq;
    return done();
  }),
  http.put(`${ONE}/level`, async ({ params, request }) => {
    const c = chatOf(params);
    if (!c) return noChat();
    c.level = (await body<{ level: AlertLevel }>(request)).level;
    keepChat(c);
    return HttpResponse.json({ level: c.level });
  }),
  http.post(`${ONE}/writing`, done),
  http.post(`${ONE}/files`, async ({ params, request }) => {
    if (globalThis.localStorage?.getItem("mock-upload") === "never") await delay("infinite");
    const sent = (await request.formData()).get("file") as File;
    const id = `cf-${uploads.size + 1}`;
    const type = sent.type || "application/octet-stream";
    const file: ChatFile = { id, name: sent.name, type, size: sent.size, ...(type.startsWith("image/") && { picture: true }), href: `${CHATS}/${String(params["id"])}/files/${id}` };
    uploads.set(id, { file, content: sent });
    return HttpResponse.json(file, { status: 201 });
  }),
  http.delete(`${ONE}/files/:file`, ({ params }) => {
    uploads.delete(String(params["file"]));
    return done();
  }),
];

async function change(params: Params, to: (m: StoredMessage) => void | Promise<void>) {
  const { c, m } = found(params);
  if (!c || !m) return noMessage();
  await to(m);
  touched(c, m);
  return HttpResponse.json(messageOf(c, m));
}

export const chatHandlers = [...reading, ...writing];
