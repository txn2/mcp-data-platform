import type { SaidBy, Topic, TopicPage } from "@/api/portal/hooks/projectTopics";
import type { ThreadEvent } from "@/api/portal/types";
import { inOneLine } from "@/components/discussion/strands";
import { MOCKUPS } from "../isMockups";
import { bookingPages } from "./mockupFiles";
import { ago, DANA, LEE, ME, PRIYA, roleOf, store } from "./projectStore";
import { filesNamed } from "./topicFiles";
import { findItem } from "./workStore";

// The Discussions of the made-up projects (#3597). The website has the topics;
// every other project starts with none. localStorage["mock-topics"] = "none",
// "one" or "fail" is a website without topics, with one, or one that cannot
// read them.

export interface StoredTopic {
  id: string;
  project: string;
  title: string;
  tags: string[];
  pinned: boolean;
  /** Somebody else wrote since the reader opened it last. */
  unread: boolean;
  /** An assistant wrote the first message. */
  assistant: boolean;
  closed?: SaidBy;
  answer?: string;
  /** The work items made from it, each from one message. */
  work: { reference: string; event: string }[];
  events: ThreadEvent[];
}

const HOUR = 60;
const DAY = 24 * HOUR;

/** Who wrote what, how many minutes ago. */
type Line = [who: string, minutes: number, body: string, more?: Partial<ThreadEvent>];

export const message = (topic: string, n: number | string, [who, minutes, body, more]: Line): ThreadEvent => ({
  id: `${topic}-e${n}`, thread_id: topic, event_type: "comment", author_id: who, author_email: who, body, format: "markdown", created_at: ago(minutes), ...more,
});

type Seed = Partial<Omit<StoredTopic, "id" | "title" | "events" | "answer">> & { /** Which message answers it, from 1. */ answer?: number };

function topic(id: string, title: string, lines: Line[], { answer, ...more }: Seed = {}): StoredTopic {
  return { id, project: "prj_web", title, tags: [], pinned: false, unread: false, assistant: false, work: [], events: lines.map((l, i) => message(id, i + 1, l)), ...(answer && { answer: `${id}-e${answer}` }), ...more };
}

const picture = bookingPages[1]!;
const shown = { resource_id: picture.id, name: picture.display_name, mime_type: picture.mime_type, size_bytes: picture.size_bytes };
/** The picture is there only where the mockups are drawn. */
const WITHOUT_THE_PIER: Line = MOCKUPS
  ? [ME, 3 * HOUR, `I tried it. This is the booking page without the Pier:\n\n![${picture.display_name}](mcp:resource:${picture.id})\n\nThe line under the list is not there yet.`, { files: [shown] }]
  : [ME, 3 * HOUR, "I tried it. The line under the list is not there yet."];

const LONGEST = "The old website has pages for every class, every teacher and every price since 2019: which of them do we keep, which get a new address, and what does somebody see who has one of the old addresses now?";

const seed = (): StoredTopic[] => [
  topic("tpc-decide", "Who decides what, and where we write it down", [
    [ME, 26 * DAY, "So that nobody waits for an answer:\n\n- **Words and photos**: Marcus decides\n- **Prices and opening hours**: the locations decide\n- **Everything else**: ask here, and I answer within a day\n\nWhat we decided goes on the page *Decisions* in Knowledge."],
    [DANA, 25 * DAY, "Good. I will add the decisions of last month to the page."],
    [LEE, 8 * DAY, "Who decides about the texts in Spanish?"],
    [ME, 8 * DAY - 40, "Marcus does, for both languages."],
  ], { pinned: true, tags: ["team"] }),
  topic("tpc-closed-location", "Do we show a location that is closed over the holidays?", [
    [DANA, 26 * HOUR, "Harbor Street and Old Mill are open on December 24 and 31 until 2 PM. The Pier is closed from December 24 to January 3.\n\nDo we leave the Pier out of the booking page on those days, or show it as closed? People call the desk when a location is suddenly gone."],
    [LEE, 22 * HOUR, "At the desk most people ask **when it opens again**, not why it is closed.", { reactions: [{ reaction: "thumbs_up", by: [DANA] }] }],
    [PRIYA, 20 * HOUR, "Leave it out of the list, and say under the list when it is back:\n\n> The Pier opens again on January 4.\n\nThe list then has only places that take bookings, and the line goes away by itself on January 4.", { reactions: [{ reaction: "thumbs_up", by: [DANA, ME] }, { reaction: "celebrate", by: [LEE] }] }],
    WITHOUT_THE_PIER,
    [PRIYA, 42, "I can add the line tomorrow. @marcus.johnson(example.com), are the dates for the Pier final?", { metadata: { mentions: [DANA] } }],
  ], { tags: ["booking", "opening hours"], answer: 3, work: [{ reference: "WEB-23", event: "tpc-closed-location-e3" }] }),
  topic("tpc-reminder", "Can the reminder go out the evening before?", [
    [PRIYA, 5 * HOUR, "We send it two hours before the session. Four people wrote last week that this is too late for them to find somebody for the children.\n\nCould it go out at 6 PM the day before?"],
    [DANA, 4 * HOUR, "For a session in the morning, yes. For one at 8 PM I would keep the two hours as well."],
    [LEE, 2 * HOUR + 10, "Then we send two. The text of the second one can be short."],
  ], { tags: ["reminders"], unread: true }),
  topic("tpc-no-phone", "Three bookings last week came without a phone number", [
    [DANA, 28 * HOUR, "I looked through the bookings of last week. Three of 214 have no phone number, all three made on a phone, at Old Mill.\n\n| Booking | Day | Location |\n| --- | --- | --- |\n| 10418 | Monday | Old Mill |\n| 10466 | Wednesday | Old Mill |\n| 10502 | Saturday | Old Mill |\n\nThe field is marked as required, so the form should not have taken them.", { metadata: { assistant: true } }],
    [PRIYA, 25 * HOUR, "The form of Old Mill is the older one. I will compare the two."],
  ], { tags: ["booking"], unread: true, assistant: true }),
  topic("tpc-photos", "Photos of the locations: which ones can we use?", [
    [LEE, 4 * DAY, "These are from the opening. The people in them said yes, apart from the group on the stairs.", { files: filesNamed("Harbor Street, front.jpg", "Old Mill, studio.jpg", "The Pier, evening.jpg") }],
    [DANA, 3 * DAY + 300, "The one of the Pier is my favorite. Do we have it without the cars?"],
    [LEE, 3 * DAY + 200, "I will ask the photographer."],
    [PRIYA, 3 * DAY + 90, "Old Mill is too dark for the first page."],
    [ME, 3 * DAY, "The terms of the photographer are attached. We may use all of them on the website, and not in print.", { files: filesNamed("Terms of the photographer.pdf") }],
  ], { tags: ["photos"] }),
  topic("tpc-old-pages", LONGEST, [
    [LEE, 6 * DAY, "There are about 400 of them. I made a list with how often each was opened this year."],
    [ME, 5 * DAY + 120, "Everything that was opened less than ten times can go."],
    [DANA, 5 * DAY, "And the others lead to the page of the location."],
  ], { tags: ["old website"] }),
  topic("tpc-gift-cards", "A page for gift cards", [
    [ME, 7 * DAY, "Harbor Street sells about 30 gift cards a month at the desk. Should people be able to buy one on the website?\n\nI would like to know this from the three locations before we plan it:\n\n1. How many do you sell in a month?\n2. Which amounts do people ask for?"],
  ]),
  topic("tpc-steps", "What do we call the three steps of a booking?", [
    [PRIYA, 10 * DAY, "The form says *Location*, *Session* and *Details*. In the test two of five people did not know what comes under *Details*."],
    [LEE, 10 * DAY - 200, "*Your details*?"],
    [DANA, 9 * DAY + 300, "**Where**, **When** and **Who**. Short enough for a phone, and the same in Spanish."],
    [ME, 9 * DAY, "That is it.", { reactions: [{ reaction: "thumbs_up", by: [PRIYA, LEE] }] }],
  ], { tags: ["booking", "words"], answer: 3 }),
  topic("tpc-parking", "Parking at Old Mill", [
    [LEE, 13 * DAY, "The car park next door closes on January 1. What do we write on the page of Old Mill?"],
    [DANA, 12 * DAY, "I will ask the owner of the building whether there are other places."],
  ]),
  topic("tpc-first-photo", "Which photo goes on the first page?", [
    [DANA, 18 * DAY, "We have two that work on a wide screen and on a phone: the large room of Harbor Street, and the group in front of the Pier."],
    [LEE, 17 * DAY, "The group. A room without people looks closed."],
    [PRIYA, 16 * DAY, "The group, for me too."],
    [ME, 15 * DAY, "The group it is. The room goes on the page of Harbor Street.", { files: filesNamed("First page, group.jpg") }],
  ], { tags: ["photos"], answer: 4, closed: { email: DANA, at: ago(14 * DAY) } }),
  topic("tpc-phone-number", "One phone number, or one for each location?", [
    [ME, 21 * DAY, "On the old website each location has its own number. The desk of Harbor Street could answer for all three."],
    [LEE, 20 * DAY, "One for each. People ask about the room and the way there, and we cannot answer that for the others."],
    [ME, 20 * DAY - 90, "Then it stays as it is."],
  ], { tags: ["opening hours"], closed: { email: ME, at: ago(19 * DAY) } }),
];

export const asked = () => {
  try {
    return globalThis.localStorage?.getItem("mock-topics") ?? "";
  } catch {
    return "";
  }
};

const ONLY: Record<string, string[]> = { none: [], one: ["tpc-reminder"] };
let topics: StoredTopic[] = seed().filter((t) => ONLY[asked()]?.includes(t.id) ?? true);
/** What the reader chose about news, by project. Leads are told of every new topic until they choose otherwise. */
export const news = new Map<string, "all" | "mine">();

export const topicsOf = (project: string) => topics.filter((t) => t.project === project);
export const topicNamed = (id: unknown) => topics.find((t) => t.id === id);
export const keepTopic = (t: StoredTopic) => void (topics = [t, ...topics]);
export const dropTopic = (t: StoredTopic) => void (topics = topics.filter((x) => x !== t));

/** What the reader may do in a project. An administrator who is not on the team may do everything. */
export const leadsIn = (project: string) => {
  const role = roleOf(store.get(project)!);
  return role === "lead" || !role;
};

const saidIn = (t: StoredTopic) => t.events.filter((e) => e.event_type === "comment" && !e.deleted_at);
const saidBy = (e: ThreadEvent): SaidBy => ({ email: e.author_email, at: e.created_at, ...(e.metadata?.["assistant"] === true && { assistant: true }) });

/** The first message in one line, without its tables. The items of a list are set apart. */
const excerptOf = (body = "") => inOneLine(body.replace(/^\|.*$/gm, "").replace(/^((?:- |\d+\. ).*)\n(?=- |\d+\. )/gm, "$1; ").replace(/(^|; )(?:- |\d+\. )/gm, "$1")).slice(0, 200);

export function topicRow(t: StoredTopic): Topic {
  const said = saidIn(t);
  const last = said.length > 1 ? said[said.length - 1] : undefined;
  return {
    id: t.id, title: t.title, started: saidBy(t.events[0]!), excerpt: excerptOf(t.events[0]!.body), tags: t.tags, pinned: t.pinned,
    ...(t.closed && { closed: t.closed }), answered: said.some((e) => e.id === t.answer), replies: said.length - 1, files: new Set(said.flatMap((e) => (e.files ?? []).map((f) => f.resource_id))).size,
    ...(last && { last: saidBy(last) }), new: t.unread,
  };
}

export function topicPage(t: StoredTopic): TopicPage {
  const lead = leadsIn(t.project);
  const work = t.work.flatMap(({ reference, event }) => {
    const item = findItem(t.project, reference);
    return item ? [{ reference, title: item.title, state: item.state, event }] : [];
  });
  return { ...topicRow(t), events: t.events, answer: t.answer, work, can: { pin: lead, change: lead || t.events[0]!.author_email === ME } };
}

export function tagsIn(project: string) {
  const all = topicsOf(project).flatMap((t) => t.tags);
  return [...new Set(all)].map((value) => ({ value, count: all.filter((x) => x === value).length })).sort((a, b) => b.count - a.count || a.value.localeCompare(b.value));
}

/** The numbers at the top of the project. */
export function topicCounts(project: string) {
  const open = topicsOf(project).filter((t) => !t.closed);
  return { open: open.length, new: open.filter((t) => t.unread).length };
}
