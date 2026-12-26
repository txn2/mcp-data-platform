import { ClipboardList, Database, Mail, Webhook, type LucideIcon } from "lucide-react";

import type { ListedSource, Outcome, RefusedLine, SourceKind, SourceProblem, SourceState } from "@/api/admin/hooks/webhookList";
import { formatTook } from "@/lib/chart";
import { DURATION, sayQuantity } from "@/lib/quantity";
import type { Tone } from "@/lib/status";
import { plural } from "@/lib/values";

// What the pages of the webhook sources call things (#3490).

export const PAGE = "/admin/webhooks";
export const NOT_HERE = "Webhooks need a database, file storage for Resources and a Trino connection to create tables. At least one of these is not configured. Ask the server administrator to add it.";
export const sourceAt = (name: string, part?: string): string => `${PAGE}/${encodeURIComponent(name)}${part ? `/${part}` : ""}`;

/** Its table among the scratch tables. */
export const tableAt = (table: string): string => `/scratch-tables?q=${encodeURIComponent(table)}`;

export const KINDS: Record<SourceKind, { label: string; help: string; icon: LucideIcon; /** What is sent, for one and for several. */ unit: [string, string] }> = {
  http: { label: "HTTP requests", help: "Another system sends events to a URL of this portal", icon: Webhook, unit: ["request", "requests"] },
  imap: { label: "Mailbox", help: "The portal checks a mailbox. Each message is an event", icon: Mail, unit: ["message", "messages"] },
  postgres: { label: "Application database", help: "The portal reads events from a table or from database notifications", icon: Database, unit: ["row", "rows"] },
  form: { label: "Form", help: "Each form submission is an event", icon: ClipboardList, unit: ["answer", "answers"] },
};

const isKind = (kind: string): kind is SourceKind => Object.keys(KINDS).includes(kind);
export const kindLabel = (kind: string): string => (isKind(kind) ? KINDS[kind].label : kind);

export const STATES: Record<SourceState, { word: string; tone: Tone; help: string }> = {
  receiving: { word: "Active", tone: "ok", help: "Received an event in the last 24 hours, and all files were created" },
  silent: { word: "Inactive", tone: "wait", help: "No event in the last 24 hours" },
  failing: { word: "Failing", tone: "bad", help: "The source cannot be read, or files could not be created" },
  off: { word: "Turned off", tone: "off", help: "No events are accepted" },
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
  unauthorized: { title: "Wrong secret or signature", answer: "401", what: "The request could not be verified.", todo: "Compare the secret of the source with the secret at the sender. Both must be the same." },
  too_large: { title: "Too large", answer: "413", what: "The request is larger than this source allows.", todo: "Raise the limit in the settings of the source, or make the sender send smaller requests. If one request contains many events, raise the maximum number of waiting events." },
  rate_limited: { title: "Rate limit exceeded", answer: "429", what: "The source received more requests per minute than allowed. The response tells the sender when to try again.", todo: "If this volume is normal, raise the limit in the settings of the source." },
  buffer_full: { title: "Too many events are waiting", answer: "503", what: "The source reached its maximum number of waiting events. The response tells the sender when to try again.", todo: "If this happens often, raise the limit in the settings of the source.", ours: true },
  spool_full: { title: "No space on the server", answer: "503", what: "The space for waiting events was full, or the oldest event had waited too long.", todo: "Open Webhooks > Servers. The events are not being saved fast enough.", ours: true },
  write_failed: { title: "Could not be saved", answer: "503", what: "The portal could not save the events. The response asked the sender to try again.", todo: "Open Webhooks > Servers. If a server was restarting, no action is needed.", ours: true },
  sender_gone: { title: "Sender disconnected", answer: "No response", what: "The sender closed the connection before it received the response. Its events may have been saved.", todo: "Increase the timeout at the sender." },
  invalid_body: { title: "Not valid JSON", answer: "400", what: "The content is not valid JSON.", todo: "Check the content that the sender sends. A source accepts only JSON." },
  unreadable: { title: "A message could not be read", answer: "No response", what: "The message is damaged. It stays in the mailbox and is not processed again.", todo: "Open the message in the mailbox. Its folder and number are shown below. If you need its content here, ask the sender to send it again." },
};

const isOutcome = (outcome: string): outcome is Outcome => Object.keys(OUTCOMES).includes(outcome);
/** Another version of the server can name one that this page does not know. */
const OTHER: OutcomeWords = { title: "Rejected", answer: "Unknown", what: "The source rejected the event.", todo: "See the server message below." };
const TOO_LARGE_ROW: OutcomeWords = { title: "Too large", answer: "None", what: "The row is larger than this source allows. It was deleted from the table and was not saved.", todo: "Raise the limit in the settings of the source. The application must then write this event again." };
const TOO_LARGE_NOTIFICATION: OutcomeWords = { ...TOO_LARGE_ROW, what: "The notification is larger than this source allows. It is lost, because the database does not store notifications.", todo: "Raise the limit in the settings of the source. The application must then send this event again." };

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

const packed = (n = 0) => `${plural(n, "file")} not created yet`;

/** Why it is in this state, in a few words. */
export function whyOf({ state, problem, last_event_at: last, waits_for: waits }: Pick<ListedSource, "state" | "problem" | "last_event_at" | "waits_for">): string {
  if (state === "off") return waits ? "Password needed" : "";
  const said: Partial<Record<SourceProblem["kind"], string>> = { cannot_read: "Cannot be read", files_not_made: packed(problem?.count), all_refused: "All requests rejected" };
  const named = problem && said[problem.kind];
  if (named) return named;
  if (state !== "silent") return "";
  return last ? `No events for ${since(last)}` : "No events received";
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
  if (kind === "http") return "Requests to its URL are answered with status 404. Events sent while the source is off are lost, unless the sender sends them again.";
  if (kind === "form") return "The form cannot be submitted, because its answers cannot be saved.";
  if (kind === "imap") return "The portal stops checking the mailbox. The messages stay in the mailbox.";
  return isOutbox(what) ? "The portal stops reading the database. New rows stay in the table until you turn the source on again." : "The portal stops reading the database. Notifications sent while the source is off are lost.";
}

/** A table is written with its schema. The channels of notifications have no dot. */
export const isOutbox = (what: string): boolean => what.replace(/^[^:]*:\s*/, "").includes(".");
