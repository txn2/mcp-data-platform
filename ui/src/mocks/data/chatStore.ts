import { GENERAL, type AlertLevel, type Chat, type ChatFile, type ChatMessage, type ChatPerson, type ChatProject, type ChatReaction, type ChatThread } from "@/api/portal/chatTypes";
import { inOneLine } from "@/components/discussion/strands";
import { nameOf, peopleOf } from "../handlers/projectLists";
import { ago, DANA, LEE, ME, PRIYA, roleOf, store } from "./projectStore";
import { mockResources } from "./resources";
import { filesNamed } from "./topicFiles";

// The chats of the made-up people (#3602, #3603, #3611). localStorage["mock-chats"]
// chooses another set or another moment: "one", "empty" (nobody wrote anywhere),
// "alone" (the reader is on no project), "longest", "many",
// "off" (no chats between people), "archived" (the website's project is),
// "writing" (two people write in the website's chat), "failed" (the messages
// cannot be read), "list-failed", "refused" (a message is not taken),
// "waiting" (there is no answer to one that is sent), "replied" (a reply in a
// thread is new) and "kept" (messages are deleted after some days).

export const asked = () => {
  try {
    return globalThis.localStorage?.getItem("mock-chats") ?? "";
  } catch {
    return "";
  }
};

export interface StoredMessage extends Omit<ChatMessage, "chat" | "mine" | "thread"> {
  /** Kept for the other answers of the server. */
  reply_to?: string;
}

export interface StoredChat {
  id: string;
  kind: Chat["kind"];
  /** Between people: the others. */
  people: ChatPerson[];
  /** Of a project that only the chats have. */
  name?: string;
  level: AlertLevel;
  read: number;
  change: number;
  left?: boolean;
  messages: StoredMessage[];
}

const KEVIN = "kevin.wilson@example.com";
const EMILY = "emily.watson@example.com";
const OLIVIA = "olivia.brooks@example.com";
const HERE = new Set([DANA, LEE, KEVIN]);

export const LONG_NAME = "The opening of the new location on the other side of the river, with everything that has to be ready before the first day";
const LONGEST = "I went through the whole list with the owner of the building this morning, and there are more open points than we thought: the sign over the door needs a permit of its own, the floor of the large room is laid only in the week after the opening, and nobody has asked the neighbors about the noise in the evening. Here is where I wrote all of it down: https://example.com/";
const LONG_PERSON: ChatPerson = { email: "maximiliana.wolfeschlegelsteinhausenbergerdorff@example.com", name: "Maximiliana Wolfeschlegelsteinhausenbergerdorff-Featherstonehaugh" };

export const personOf = (email: string): ChatPerson => ({ email, name: nameOf(email) ?? email, ...(HERE.has(email) && { here: true }) });

type More = Partial<Pick<StoredMessage, "files" | "sent_with" | "edited_at" | "deleted">> & { reactions?: [ChatReaction["reaction"], ...string[]][]; replies?: Line[] };
type Line = [by: string | ChatPerson, minutes: number, text: string, more?: More];

type Seed = { people?: (string | ChatPerson)[]; name?: string; unread?: number; level?: AlertLevel; left?: boolean };

const asPerson = (p: string | ChatPerson) => (typeof p === "string" ? personOf(p) : p);

/** A chat with these messages. Replies get their number by when they were written, as the server gives it. */
function chat(id: string, lines: Line[], { people, name, unread = 0, level, left }: Seed = {}): StoredChat {
  const said = lines.flatMap(([by, minutes, text, more = {}], i) => {
    const own = `${id}-m${i + 1}`;
    return [{ id: own, by, minutes, text, more, reply_to: undefined as string | undefined }, ...(more.replies ?? []).map(([b, m, t, x = {}], n) => ({ id: `${own}-r${n + 1}`, by: b, minutes: m, text: t, more: x, reply_to: own }))];
  }).sort((a, b) => b.minutes - a.minutes);
  const messages = said.map(({ id: own, by, minutes, text, more: { reactions = [], replies: _replies, files = [], ...more }, reply_to }, i): StoredMessage => ({
    id: own, seq: i + 1, change: i + 1, by: asPerson(by), text, files, at: ago(minutes), reactions: reactions.map(([reaction, ...who]) => ({ reaction, by: who })), ...(reply_to && { reply_to }), ...more,
  }));
  return { id, kind: people ? "direct" : id === GENERAL ? "general" : "project", people: (people ?? []).map(asPerson), name, level: level ?? (people ? "all" : "me"), read: messages.length - unread, change: messages.length, left, messages };
}

/** Files of a chat of a project are in its Resources. They are there only where the mockups are drawn. */
const filed = (...names: string[]): ChatFile[] => filesNamed(...names).map(({ resource_id: id, name, mime_type: type = "", size_bytes: size = 0 }) => ({ id, name, type, size, ...(type.startsWith("image/") && { picture: true }), href: `/api/v1/portal/chats/prj_web/files/${id}`, resource: id }));
const sheet = (id: string, name: string, size: number, chatId: string): ChatFile => ({ id, name, type: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", size, href: `/api/v1/portal/chats/${chatId}/files/${id}` });

const WEBSITE: Line[] = [
  [DANA, 1690, "The photos of Harbor Street are in. The ones of Old Mill come tomorrow morning.", { files: filed("Harbor Street, front.jpg"), reactions: [["celebrate", ME, LEE, KEVIN]] }],
  [ME, 1660, "They look great. With these we can finish WEB-26."],
  [KEVIN, 430, "**Bookings, week 49.** The three locations took 4% more than the week before. Old Mill is down 11%.", { sent_with: "Claude", reactions: [["eyes", DANA]] }],
  [LEE, 190, "The photographer wants the signed terms today, or we lose January 8. @sarah.chen(example.com) can you sign?", {
    files: filed("Terms of the photographer.pdf"),
    replies: [[ME, 182, "Yes, after 3:00."], [LEE, 64, "They just called again."]],
  }],
  [DANA, 42, "Is somebody at Old Mill tomorrow at 7:30? The photographer comes with the lights."],
  [LEE, 39, "I am. I have the keys.", { reactions: [["thanks", DANA]] }],
  [LEE, 38, "Which door do they use?"],
];

const website = (more: Line[] = [], seed: Seed = { unread: 3 }) => chat("prj_web", [...WEBSITE, ...more], seed);

const general = () => chat(GENERAL, [[PRIYA, 2950, "The office is closed on Monday."], [EMILY, 2940, "Thank you!"]]);

const typical = (): StoredChat[] => [
  website(),
  general(),
  chat("cht-marcus", [[ME, 1500, "Thank you for the numbers yesterday.", { reactions: [["thumbs_up", DANA]] }], [DANA, 12, "When are you getting to the export fix? The weekly file still leaves out the returns, and I add them by hand."]], { people: [DANA], unread: 1 }),
  chat("prj_report", [[PRIYA, 1580, "The draft is with finance until Friday."]]),
  chat("cht-lunch", [[KEVIN, 2900, "Lunch at 12:30?", { reactions: [["thumbs_up", ME, EMILY]] }]], { people: [EMILY, KEVIN] }),
  chat("cht-lisa", [[LEE, 4300, "I moved the training to Thursday."]], { people: [LEE], level: "none" }),
  chat("cht-olivia", [[OLIVIA, 9000, "All my notes are in Resources."]], { people: [{ ...personOf(OLIVIA), left: true }], left: true }),
];

const longest = (): StoredChat[] => [
  { ...website([[LONG_PERSON, 6, `${LONGEST}${"a".repeat(140)}`, { files: [sheet("cf-long", `${LONG_NAME}.xlsx`, 58_000, "prj_web")] }]]), name: LONG_NAME },
  chat("cht-long", Array.from({ length: 128 }, (_, i): Line => [LONG_PERSON, 3 + (127 - i) * 9, i === 127 ? LONGEST : `Point ${i + 1} is done.`]), { people: [LONG_PERSON], unread: 128 }),
  chat("cht-five", [[{ email: "layla@example.com", name: "ليلى منصور" }, 90, "السلام عليكم، هل الشحنة جاهزة؟"]], { people: [{ email: "layla@example.com", name: "ليلى منصور" }, LONG_PERSON, { email: "xiaoming@example.com", name: "王小明" }, { email: "no.name@example.com", name: "no.name@example.com" }] }),
  ...typical().slice(1),
];

const SHORT = ["The photographer is here.", "Done.", "Can someone check the back door?", "I put it in the plan.\n\n- the keys\n- the lights"];
const WRITERS = [DANA, LEE, PRIYA, KEVIN];
const FIRST = ["Ada", "Ben", "Chloe", "Dario", "Elif", "Farah", "Goran", "Hanna", "Ivo", "Jana", "Kofi", "Lena"];
const LAST = ["Almeida", "Brandt", "Costa", "Diaz", "Eriksen", "Fischer", "Greco"];
const other = (i: number): ChatPerson => ({ email: `${FIRST[i % 12]}.${LAST[i % 7]}${i}@example.com`.toLowerCase(), name: `${FIRST[i % 12]} ${LAST[i % 7]}` });

const many = (): StoredChat[] => [
  chat("prj_web", [...Array.from({ length: 140 }, (_, i): Line => [WRITERS[i % 4]!, 12_000 - i * 70, SHORT[i % 4]!]), ...WEBSITE], { unread: 128 }),
  ...typical().slice(1),
  ...Array.from({ length: 212 }, (_, i) => (i % 3
    ? chat(`cht-${i}`, [[other(i), 9100 + i * 300, "Thanks!"]], { people: [other(i)] })
    : chat(`prj_store_${i}`, [[KEVIN, 9100 + i * 300, "The delivery is in."]], { name: `Store ${String(i + 1).padStart(3, "0")}`, unread: i < 12 ? 1 : 0, level: "all" }))),
];

const SETS: Record<string, () => StoredChat[]> = {
  one: () => [chat("cht-marcus", [[DANA, 4, "ok"]], { people: [DANA] })],
  empty: () => [],
  alone: () => [general()],
  longest,
  many,
  replied: () => [website([], { unread: 4 }), ...typical().slice(1)],
  off: () => typical().filter((c) => c.kind !== "direct"),
};

let chats: StoredChat[] = [];
/** What the chats start with again, for a test. */
export const resetChats = () => void (chats = (SETS[asked()] ?? typical)());
resetChats();

const isArchived = (id: string) => asked() === "archived" && id === "prj_web" || store.get(id)?.summary.status === "archived";

/** A chat that the reader can open. A channel is there before somebody writes in it. */
export function chatNamed(id: unknown): StoredChat | undefined {
  const known = chats.find((c) => c.id === id);
  if (known || typeof id !== "string" || !(id === GENERAL || store.has(id))) return known;
  return chat(id, []);
}

export const keepChat = (c: StoredChat) => void (chats = [c, ...chats.filter((x) => x !== c)]);

/** The chat with these people, made when there is none. */
export function chatWith(people: string[]): StoredChat {
  const key = (all: string[]) => [...all].map((e) => e.toLowerCase()).sort().join(" ");
  const known = chats.find((c) => c.kind === "direct" && key(c.people.map((p) => p.email)) === key(people));
  if (known) return known;
  const made = chat(`cht-${key(people).replace(/\W+/g, "-")}`, [], { people });
  chats = [...chats, made];
  return made;
}

const textOf = (m: StoredMessage) => (m.deleted ? "" : inOneLine(m.text));
const first = (name: string) => name.split(" ")[0]!;
const nameOfChat = (c: StoredChat) => (c.kind === "general" ? "General" : c.name) ?? (c.kind === "project" ? store.get(c.id)?.summary.name : c.people.length > 1 ? c.people.map((p) => first(p.name)).join(", ") : c.people[0]?.name) ?? c.id;
const peopleIn = (c: StoredChat): ChatPerson[] => {
  if (c.kind === "general") return [ME, ...WRITERS, EMILY].map(personOf).sort((a, b) => a.name.localeCompare(b.name));
  if (c.kind === "direct") return [personOf(ME), ...c.people];
  const project = store.get(c.id);
  return project ? peopleOf(project).map((p) => personOf(p.email)) : [personOf(ME), personOf(KEVIN)];
};

/** Everybody in it, the reader first. */
export const everybodyIn = (c: StoredChat) => peopleIn(c).map((p) => (p.email === ME ? { ...p, here: true } : p)).sort((a, b) => Number(b.email === ME) - Number(a.email === ME));

function moderates(c: StoredChat): boolean {
  const project = c.kind === "project" ? store.get(c.id) : undefined;
  return project !== undefined && ["lead", ""].includes(roleOf(project) ?? "");
}

/** What a project is in, as far as the reader opens it. */
function placeOf(id: string, name: string, archived: boolean): ChatProject {
  const above = (of: string): string[] => {
    const parent = store.get(of)?.summary.parent_id;
    return parent && store.has(parent) && !store.get(of)?.hiddenAbove ? [...above(parent), parent] : [];
  };
  const parents = above(id);
  return { id, name, archived, key: store.get(id)?.key, parent: parents[parents.length - 1], in: parents.map((p) => store.get(p)!.summary.name) };
}

export function chatRow(c: StoredChat): Chat {
  const last = c.messages[c.messages.length - 1];
  const fresh = c.messages.filter((m) => m.seq > c.read && m.by.email !== ME && !m.deleted);
  const archived = c.kind === "project" && isArchived(c.id);
  const why = archived ? "archived" : c.left ? "left" : undefined;
  const name = nameOfChat(c);
  return {
    id: c.id, kind: c.kind, name, people: c.people, people_count: peopleIn(c).length,
    ...(c.kind === "project" && { project: placeOf(c.id, name, archived) }),
    ...(last && { last: { seq: last.seq, by: last.by, mine: last.by.email === ME, text: textOf(last), at: last.at, files: last.files.length } }),
    unread: fresh.length, named: fresh.some((m) => m.text.includes("@sarah.chen(")), read_seq: c.read, level: c.level,
    can: { write: !why, moderate: moderates(c) }, ...(why && { why_not: why }), change: c.change,
  };
}

/** The channels of the projects that the reader is on and nobody wrote in yet. */
const quiet = () => (asked() === "alone" ? [] : [...store.entries()].filter(([id, p]) => roleOf(p) && !chats.some((c) => c.id === id)).map(([id]) => chatNamed(id)!));

/** General, the channels of the reader's projects, and the chats with people that somebody wrote in: the latest first. */
export function chatRows(): Chat[] {
  const channels = [...(chats.some((c) => c.id === GENERAL) ? [] : [chatNamed(GENERAL)!]), ...quiet()];
  const rows = [...chats.filter((c) => c.kind !== "direct" || c.messages.length > 0), ...channels].map((c) => ({ ...chatRow(c), ...(c.kind !== "direct" && { people_count: 0 }) }));
  return rows.filter((c) => !c.project?.archived).sort((a, b) => (b.last?.at ?? "").localeCompare(a.last?.at ?? "") || a.name.localeCompare(b.name));
}

function threadOf(c: StoredChat, m: StoredMessage): ChatThread | undefined {
  const replies = c.messages.filter((r) => r.reply_to === m.id && !r.deleted);
  const last = replies[replies.length - 1];
  if (!last) return undefined;
  const people = [...new Map(replies.map((r) => [r.by.email, r.by])).values()].slice(0, 3);
  return { count: replies.length, last_at: last.at, last_seq: last.seq, people };
}

export function messageOf(c: StoredChat, m: StoredMessage): ChatMessage {
  const thread = m.reply_to ? undefined : threadOf(c, m);
  return { ...m, chat: c.id, mine: m.by.email === ME, ...(thread && { thread }) };
}

/** Writes down that a message changed, for those who ask what did. */
export function touched(c: StoredChat, m: StoredMessage) {
  m.change = ++c.change;
  const top = m.reply_to && c.messages.find((x) => x.id === m.reply_to);
  if (top) top.change = ++c.change;
}

let made = 0;
export function say(c: StoredChat, message: Pick<StoredMessage, "text" | "files"> & Partial<StoredMessage>, by = ME): StoredMessage {
  const seq = (c.messages[c.messages.length - 1]?.seq ?? 0) + 1;
  const m: StoredMessage = { id: `${c.id}-n${++made}`, seq, change: 0, by: personOf(by), at: new Date().toISOString(), reactions: [], ...message };
  c.messages = [...c.messages, m];
  touched(c, m);
  if (by === ME) c.read = seq;
  keepChat(c);
  return m;
}

/** What was uploaded and not posted yet, and what a file holds. */
export const uploads = new Map<string, { file: ChatFile; content?: Blob }>();
export const contentOf = (file: ChatFile) => (file.resource ? mockResources.content[file.resource] : undefined);

/** Who writes in the website's chat now. */
export const writersIn = (id: unknown) => (asked() === "writing" && id === "prj_web" ? [personOf(DANA), personOf(LEE)] : []);

export const WHY_OFF = "Chats between people are turned off here. They need an encryption key, and an administrator can set one.";
