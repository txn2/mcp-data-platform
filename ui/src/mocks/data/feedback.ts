import type { Thread, ThreadEvent, ThreadChainChangeset } from "@/api/portal/types";
import { MOCKUPS } from "../isMockups";
import { bookingPages } from "./mockupFiles";

// The conversations of the mock portal: on assets, collections, a prompt and
// knowledge pages, and the general ones. The reader is Sarah Chen.

export const ME = "sarah.chen@example.com";
const DAVID = "david.park@example.com";
const LISA = "lisa.chang@example.com";
const PRIYA = "priya.patel@example.com";
const MARCUS = "marcus.johnson@example.com";
const EMILY = "emily.watson@example.com";
const CARLOS = "carlos.rodriguez@example.com";

const HOUR = 60;
const DAY = 24 * HOUR;
const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

/** What a conversation is about, as the lists name it. */
export interface MockAbout {
  type: Thread["target_type"];
  id?: string;
  name?: string;
  gone?: boolean;
}

export interface MockThread extends Thread {
  about: MockAbout;
  /** Somebody else wrote since the reader last opened it. */
  unread: boolean;
}

type Line = Omit<Partial<ThreadEvent>, "created_at"> & { who: string; ago: number };
type Start = Partial<Thread> & Pick<Thread, "id" | "kind"> & { about?: MockAbout; unread?: boolean; lines: Line[] };

const Q4: MockAbout = { type: "asset", id: "ast-001", name: "Q4 Revenue Dashboard" };
const Q3: MockAbout = { type: "asset", id: "ast-002", name: "Q3 Regional Review" };
const REVIEW: MockAbout = { type: "collection", id: "col-001", name: "Q4 Performance Review" };
const PAGE: MockAbout = { type: "knowledge_page", id: "kp-seed-2", name: "Revenue Definition" };
const GONE: MockAbout = { type: "asset", id: "ast-gone", name: "Returns by region", gone: true };
const GENERAL: MockAbout = { type: "standalone" };

const FIELD = { asset: "asset_id", collection: "collection_id", prompt: "prompt_id", knowledge_page: "knowledge_page_id", project: "project_id" } as const;

const starts: Start[] = [
  {
    id: "thr-asset-1", kind: "correction", about: Q4, requires_resolution: true, unread: true, title: "We don't use that term", target_version: 2,
    anchor: { type: "text_quote", exact: "monthly active users", prefix: "the ", suffix: " metric" },
    lines: [
      { who: DAVID, ago: 2 * DAY, body: "We call these 'active practitioners', not 'monthly active users'." },
      { who: ME, ago: 2 * DAY - 140, body: "Good catch, updating the dashboard copy." },
      { who: DAVID, ago: 9 * HOUR, body: "Thanks — section 2 still has the old term." },
      { who: DAVID, ago: 5 * HOUR, body: "@sarah.chen(example.com) can you confirm the wording before we publish?", metadata: { mentions: [ME] } },
    ],
  },
  {
    id: "thr-week", kind: "question", about: Q3, requires_resolution: true, unread: true,
    lines: [
      { who: LISA, ago: 7 * HOUR, body: "Which week does this start with? The managers in the North will ask on Monday." },
      { who: PRIYA, ago: 6 * HOUR, body: "I think it is Monday." },
    ],
  },
  {
    id: "thr-asset-2", kind: "question", about: Q4, status: "answered",
    lines: [
      { who: ME, ago: 4 * DAY, body: "Which source feeds the revenue column?" },
      { who: DAVID, ago: 4 * DAY - 330, body: "It's the finance mart, refreshed nightly." },
    ],
  },
  {
    id: "thr-fixed", kind: "correction", about: REVIEW, status: "answered", validation_state: "pending",
    lines: [
      { who: ME, ago: 3 * DAY, body: "The returns report is missing here." },
      { who: MARCUS, ago: 2 * DAY, body: "I put it in, after the sales." },
      { who: MARCUS, ago: 2 * DAY - 1, event_type: "validation_request" },
    ],
  },
  { id: "thr-coll-1", kind: "suggestion", about: REVIEW, unread: true, lines: [{ who: DAVID, ago: 6 * DAY, body: "A glossary up front would help new readers." }] },
  {
    // Settled by an insight, which became a change of the catalog.
    id: "thr-asset-3", kind: "correction", about: Q4, status: "resolved", requires_resolution: true, insight_id: "ins_7f3a9b2c1d4e", title: "Churn is actually retention",
    lines: [
      { who: DAVID, ago: 8 * DAY, body: "The 'churn' column measures monthly active retention, not churn." },
      { who: ME, ago: 8 * DAY - 345, event_type: "insight_linked" },
    ],
  },
  {
    id: "thr-kp-1", kind: "correction", about: PAGE, title: "Fiscal year start is wrong",
    lines: [{ who: DAVID, ago: 9 * DAY, body: "This page says the fiscal year starts in January, but it starts in February." }],
  },
  {
    id: "thr-kp-2", kind: "question", about: { type: "knowledge_page", id: "kp-seed-5", name: "Returns and Refunds Logic" }, unread: true,
    lines: [{ who: EMILY, ago: 26 * HOUR, body: "@sarah.chen(example.com), is a gift card a sale on the day it is bought?", metadata: { mentions: [ME] } }],
  },
  {
    id: "thr-work-1", kind: "comment", about: { type: "knowledge_page", id: "kp_wi_23", name: "Pick which locations take bookings" }, status: "answered",
    lines: [
      { who: MARCUS, ago: 5 * DAY, body: "The Pier has nobody at the desk on Sundays. Shall we leave it out for now?", reactions: [{ reaction: "eyes", by: [ME] }] },
      { who: ME, ago: 5 * DAY - 40, body: "Yes. It can come in **January**, before the reminders go out.", format: "markdown", reactions: [{ reaction: "thumbs_up", by: [MARCUS] }] },
    ],
  },
  {
    id: "thr-work-2", kind: "comment", about: { type: "knowledge_page", id: "kp_wi_23", name: "Pick which locations take bookings" },
    lines: [{ who: LISA, ago: 7 * DAY, body: "Opening hours, as I wrote them down:\nPier: 9 to 5\n*Harbor Street*: 8 to 6, <closed on Mondays>", format: "plain" }],
  },
  { id: "thr-rating", kind: "rating", about: Q3, status: "resolved", lines: [{ who: CARLOS, ago: 10 * DAY, event_type: "rating", rating: 4, body: "Clear, and quick to read." }] },
  { id: "thr-gone", kind: "correction", about: GONE, status: "wont_fix", lines: [{ who: MARCUS, ago: 12 * DAY, body: "East is missing a store." }, { who: ME, ago: 11 * DAY, body: "That store closed in spring." }] },
  { id: "thr-standalone-1", kind: "comment", about: GENERAL, unread: true, lines: [{ who: DAVID, ago: 3 * HOUR, body: "The Monday refresh landed Tuesday again this week." }] },
  {
    id: "thr-gen-2", kind: "question", about: GENERAL, requires_resolution: true, status: "answered",
    lines: [
      { who: ME, ago: DAY, body: "Which numbers do we use for the week of a holiday?" },
      { who: LISA, ago: 20 * HOUR, body: "The same as in any other week. The page “How we count sales” says so." },
    ],
  },
  { id: "thr-gen-3", kind: "suggestion", about: GENERAL, requires_resolution: true, lines: [{ who: PRIYA, ago: 2 * DAY, body: "The weekly report should start with what changed, not with the totals." }] },
  { id: "thr-gen-4", kind: "correction", about: GENERAL, status: "resolved", lines: [{ who: CARLOS, ago: 5 * DAY, body: "Two stores have the same number in the store list." }, { who: LISA, ago: 4 * DAY, body: "Fixed. The older one was closed." }] },
];

/** A comment with everything a comment can hold (#3731). */
function forMockups(): Start[] {
  const pictures = bookingPages;
  const [before, after] = pictures.map((f, i) => `![${i ? "The list without the Pier" : "The list with the Pier"}](mcp:resource:${f.id})`);
  const body = `I went through it at **Harbor Street** this morning.

1. Open the booking page and pick a location. The Pier is still offered:

   ${before}

2. Save the new list, and open the page again:

   ${after}

| Location | Opens | Bookings |
| --- | --- | --- |
| Harbor Street | 8 to 6 | Yes |
| Old Mill | 9 to 5 | Yes |
| The Pier | 9 to 5 | From January |

- [x] Leave out the Pier
- [ ] Tell the desk at Harbor Street
- [ ] Put it back in January`;
  return [{
    id: "thr-work-3", kind: "comment", about: { type: "knowledge_page", id: "kp_wi_23", name: "Pick which locations take bookings" },
    lines: [{ who: ME, ago: 90, body, format: "markdown", files: pictures.map((f) => ({ resource_id: f.id, name: f.original_filename ?? f.filename, mime_type: f.mime_type, size_bytes: f.size_bytes })) }],
  }];
}

const FIRST = ["Do these numbers include online orders?", "The chart is cut off on my phone.", "Could this also show last year?", "The totals are the same as last week. Is that right?", "This is what I needed. Thank you."];
const KINDS: Thread["kind"][] = ["question", "correction", "suggestion", "question", "comment"];
const WHO = [LISA, MARCUS, EMILY, CARLOS, PRIYA];

/** Older ones, so that the lists have a second page. */
function older(i: number): Start {
  const general = i % 3 === 0;
  return {
    id: `thr-old-${i}`, kind: KINDS[i % KINDS.length]!, about: general ? GENERAL : [Q4, REVIEW, Q3, PAGE][i % 4], status: i % 2 ? "resolved" : "answered",
    lines: [{ who: WHO[(i * 2) % WHO.length]!, ago: (14 + i) * DAY, body: FIRST[i % FIRST.length] }, { who: i % 4 ? DAVID : ME, ago: (14 + i) * DAY - 200, body: "I looked at it. Tell me when something is still open." }],
  };
}

const all: Start[] = [...(MOCKUPS ? forMockups() : []), ...starts, ...Array.from({ length: 80 }, (_, i) => older(i))];

/** Every message and change of a conversation, by its number, the oldest first. */
export const mockThreadEvents = (): Record<string, ThreadEvent[]> =>
  Object.fromEntries(all.map(({ id, lines }) => [id, lines.map(({ who, ago: minutes, ...e }, i) => ({ id: `${id}-e${i + 1}`, thread_id: id, event_type: "comment", author_id: who, author_email: who, created_at: ago(minutes), ...e }) as ThreadEvent)]));

export const mockThreads = (): MockThread[] =>
  all.map(({ lines, about = Q4, unread = false, ...rest }) => ({
    target_type: about.type,
    ...(about.type !== "standalone" && { [FIELD[about.type]]: about.id }),
    author_id: lines[0]!.who, author_email: lines[0]!.who, status: "open", requires_resolution: false, validation_state: "none",
    created_at: ago(lines[0]!.ago), updated_at: ago(lines[lines.length - 1]!.ago), about, unread, ...rest,
  }) as MockThread);

/** What became of a conversation that went on as an insight. */
export const mockThreadChains: Record<string, { thread_id: string; insight_id?: string; changesets: ThreadChainChangeset[] }> = {
  "thr-asset-3": {
    thread_id: "thr-asset-3",
    insight_id: "ins_7f3a9b2c1d4e",
    changesets: [{ id: "cs_9a8b7c6d5e4f", target_urn: "urn:li:dataset:(urn:li:dataPlatform:trino,hive.sales.churn,PROD)", change_type: "update_description", created_at: ago(8 * DAY - 345), rolled_back: false }],
  },
};
