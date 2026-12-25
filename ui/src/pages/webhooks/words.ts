import { ClipboardList, Database, Mail, Webhook, type LucideIcon } from "lucide-react";

import type { ListedSource, Outcome, RefusedLine, SourceKind, SourceProblem, SourceState } from "@/api/admin/hooks/webhookList";
import { formatTook } from "@/lib/chart";
import { DURATION, sayQuantity } from "@/lib/quantity";
import type { Tone } from "@/lib/status";
import { plural } from "@/lib/values";

// What the pages of the webhook sources call things (#3490).

export const PAGE = "/admin/webhooks";
export const NOT_HERE = "They need a database, a storage for Resources, and a Trino connection to make their tables with. One of these is missing, so there are no sources and none can be made. Whoever runs the server can add it.";
export const sourceAt = (name: string, part?: string): string => `${PAGE}/${encodeURIComponent(name)}${part ? `/${part}` : ""}`;

/** Its table among the scratch tables. */
export const tableAt = (table: string): string => `/scratch-tables?q=${encodeURIComponent(table)}`;

export const KINDS: Record<SourceKind, { label: string; help: string; icon: LucideIcon; /** What is sent, for one and for several. */ unit: [string, string] }> = {
  http: { label: "Posted requests", help: "Another system sends its events to an address of this portal", icon: Webhook, unit: ["request", "requests"] },
  imap: { label: "Mailbox", help: "The portal reads a mailbox. Each message is an event", icon: Mail, unit: ["message", "messages"] },
  postgres: { label: "Application database", help: "The portal reads a table or the notifications of a database", icon: Database, unit: ["row", "rows"] },
  form: { label: "Form", help: "Each time a form is sent", icon: ClipboardList, unit: ["answer", "answers"] },
};

const isKind = (kind: string): kind is SourceKind => Object.keys(KINDS).includes(kind);
export const kindLabel = (kind: string): string => (isKind(kind) ? KINDS[kind].label : kind);

export const STATES: Record<SourceState, { word: string; tone: Tone; help: string }> = {
  receiving: { word: "Receiving", tone: "ok", help: "An event in the last 24 hours, and everything is packed" },
  silent: { word: "Silent", tone: "wait", help: "No event in the last 24 hours" },
  failing: { word: "Failing", tone: "bad", help: "It cannot be read, or events could not be packed into a file" },
  off: { word: "Turned off", tone: "off", help: "Nothing is accepted" },
};

export const stateLabel = (state: string): string => (state in STATES ? STATES[state as SourceState].word : state);

/** A silent source that somebody has to look at is not only quiet. */
export const toneOf = ({ state, problem }: Pick<ListedSource, "state" | "problem">): Tone => (problem ? "bad" : STATES[state].tone);

interface OutcomeWords {
  title: string;
  /** What the sender was told. */
  answer: string;
  what: string;
  todo: string;
  /** It was the portal that could not, and not the sender that was wrong. */
  ours?: boolean;
}

/** Why something was not accepted, and what to do about it. */
export const OUTCOMES: Record<Outcome, OutcomeWords> = {
  unauthorized: { title: "Wrong secret or signature", answer: "401", what: "The request did not prove that it comes from the sender.", todo: "Compare the secret of the source with the one that the sender uses, and enter the same one in both places." },
  too_large: { title: "Too large", answer: "413", what: "It is larger than this source accepts.", todo: "Raise the limit in the settings of the source, or let the sender send less at once. If one request holds very many events, raise the number of events that may wait." },
  rate_limited: { title: "Too many in a minute", answer: "429", what: "The source accepts only so many requests in a minute. The sender was told when to try again.", todo: "If this many are normal, raise the limit in the settings of the source." },
  buffer_full: { title: "Too many events are waiting", answer: "503", what: "The source had no room for more events in memory. The sender was told when to try again.", todo: "If this happens often, raise the limit in the settings of the source.", ours: true },
  spool_full: { title: "No room on the server", answer: "503", what: "The space for events that wait to be saved was used up, or the oldest of them had waited for too long.", todo: "Look at Servers on the page Webhooks: the events there are not saved fast enough.", ours: true },
  write_failed: { title: "Could not be saved", answer: "503", what: "The portal could not save the events. The sender was told to try again.", todo: "Look at Servers on the page Webhooks. If a server was restarting, nothing has to be done.", ours: true },
  sender_gone: { title: "The sender did not wait", answer: "No answer", what: "The sender closed the connection before it got the answer. Its events may be saved all the same.", todo: "Let the sender wait longer for the answer." },
  invalid_body: { title: "Not valid JSON", answer: "400", what: "The content could not be read as JSON.", todo: "Look at what the sender sends. A source accepts only JSON." },
  unreadable: { title: "A message could not be read", answer: "No answer", what: "The message is damaged. It stays in the mailbox, and the portal does not try it again.", todo: "Open the message in the mailbox. The folder and the number of the message are below. If you need it here, ask the sender for a new one." },
};

const isOutcome = (outcome: string): outcome is Outcome => Object.keys(OUTCOMES).includes(outcome);
/** Another version of the server can name one that this page does not know. */
const OTHER: OutcomeWords = { title: "Refused", answer: "Not known", what: "The source did not accept it.", todo: "Read what the server noted below." };
const TOO_LARGE_ROW: OutcomeWords = { title: "Too large", answer: "None", what: "The row is larger than this source accepts. It was removed from the table, and it is not saved.", todo: "Raise the limit in the settings of the source. The application has to write this event again." };
const TOO_LARGE_NOTIFICATION: OutcomeWords = { ...TOO_LARGE_ROW, what: "The notification is larger than this source accepts. It is lost: the database does not keep notifications.", todo: "Raise the limit in the settings of the source. The application has to send this event again." };

export const outcomeTitle = (outcome: string): string => (isOutcome(outcome) ? OUTCOMES[outcome].title : OTHER.title);
export const isOurs = (outcome: string): boolean => isOutcome(outcome) && OUTCOMES[outcome].ours === true;

/** What a source reads by itself has no sender that gets an answer. */
export function outcomeWords({ outcome, reason }: Pick<RefusedLine, "outcome" | "reason">, kind?: SourceKind): OutcomeWords {
  if (kind === "postgres" && outcome === "too_large") return /notif|channel/i.test(reason) ? TOO_LARGE_NOTIFICATION : TOO_LARGE_ROW;
  return isOutcome(outcome) ? OUTCOMES[outcome] : OTHER;
}

const MINUTE = 60_000;
const inWhole = (ms: number, unit: number) => sayQuantity((Math.max(unit, Math.round(ms / unit) * unit)) / 1000, DURATION);

/** "40 minutes", "2 days": a time in whole units, the largest that says enough. */
export function sayGap(ms: number): string {
  if (ms < 60 * MINUTE) return inWhole(ms, MINUTE);
  return inWhole(ms, ms < 2 * 1440 * MINUTE ? 60 * MINUTE : 1440 * MINUTE);
}
export const since = (at: string, now = Date.now()): string => sayGap(now - Date.parse(at));
export const sayMinutes = (minutes: number): string => sayQuantity(minutes * 60, DURATION);
export const sayAnswered = (ms: number): string => formatTook(ms);

const packed = (n = 0) => `${plural(n, "file")} not made yet`;

/** Why it is in this state, in a few words. */
export function whyOf({ state, problem, last_event_at: last, waits_for: waits }: Pick<ListedSource, "state" | "problem" | "last_event_at" | "waits_for">): string {
  if (state === "off") return waits ? "Waits for its password" : "";
  const said: Partial<Record<SourceProblem["kind"], string>> = { cannot_read: "It cannot be read", files_not_made: packed(problem?.count), all_refused: "Everything is refused" };
  const named = problem && said[problem.kind];
  if (named) return named;
  if (state !== "silent") return "";
  return last ? `No event for ${since(last)}` : "Never received an event";
}

/** What it takes its events from: "Mailbox invoices@example.com". */
export function whatOf({ kind, what }: Pick<ListedSource, "kind" | "what">): string {
  if (!what || kind === "http") return kindLabel(kind);
  return { form: `Form “${what}”`, imap: `Mailbox ${what}`, postgres: `Database ${what}` }[kind];
}

/** The address that a sender posts to. */
export const addressOf = (name: string): string => `${window.location.origin}/hooks/${name}`;

/** What happens while a source is off. */
export function whileOff({ kind, what }: Pick<ListedSource, "kind" | "what">): string {
  if (kind === "http") return "Requests to its address are answered with 404, as if there were no source. An event that is sent meanwhile is lost, unless the sender sends it again later.";
  if (kind === "form") return "The form can no longer be sent, because its answers cannot be kept.";
  if (kind === "imap") return "The portal no longer reads the mailbox. The messages stay there.";
  return isOutbox(what) ? "The portal no longer reads the database. New rows wait in the table until you turn it on again." : "The portal no longer reads the database. Notifications that are sent meanwhile are lost.";
}

/** A table is written with its schema. The channels of notifications have no dot. */
export const isOutbox = (what: string): boolean => what.replace(/^[^:]*:\s*/, "").includes(".");
