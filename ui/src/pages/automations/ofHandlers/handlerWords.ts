import type { FullAutomation } from "@/api/automations/one";
import type { HandlerKind, HandlersOf, OfHandler } from "@/api/automations/of";
import type { HandlerType, ListedAutomation } from "@/api/automations/types";
import { nextRuns, readCron } from "@/lib/scheduleCron";
import type { Here } from "@/lib/scheduleWords";
import { plural, sayWhen } from "@/lib/values";
import type { Switchable } from "../parts/useOnOff";
import { dayAndTime } from "../schedules/scheduleText";
import { HANDLER, quoted, saySchedule, sayTask } from "../words";
import { sayProject } from "./projectEvents";

// What the part "Handlers" of an automation says about each of them (#3409).

export type Group = "times" | "outside" | "files" | "projects" | "calls" | "tasks";
export const GROUPS: Record<Group, string> = { times: "At fixed times", outside: "From outside", files: "When a file changes", projects: "When something happens in a project", calls: "On calls to a connection", tasks: "Portal tasks" };

export const GROUP_OF: Record<HandlerType, Group> = { schedule: "times", form: "outside", endpoint: "outside", webhook: "outside", data: "files", project: "projects", policy: "calls", transform: "calls", watch: "calls", integration: "tasks" };

export const isOnCalls = (type: HandlerType): boolean => GROUP_OF[type] === "calls";
/** The others are asked and answer. They start no run of their own. */
export const startsRuns = (type: HandlerType): boolean => !["endpoint", "form", "policy", "transform", "integration"].includes(type);
export const kindName = (type: HandlerType): string => HANDLER[type].name.toLowerCase();

/** What one can add, in the order of the menu. */
export const OFFERS: { kind: HandlerKind; type: HandlerType; hint: string }[] = [
  { kind: "schedule", type: "schedule", hint: "Every day, week or month, at the times you select" },
  { kind: "endpoint", type: "form", hint: "People open the form at its own address and send it" },
  { kind: "endpoint", type: "endpoint", hint: "A website or another system calls an address and gets an answer, such as the stock of a store" },
  { kind: "webhook", type: "webhook", hint: "Another system sends an event, such as a new order" },
  { kind: "data", type: "data", hint: "A file gets a new version, such as a new price list" },
  { kind: "project", type: "project", hint: "Such as a work item that becomes blocked, or a new logbook entry" },
  { kind: "policy", type: "policy", hint: "It checks calls before they are sent and can stop them, such as refunds over $500" },
  { kind: "transform", type: "transform", hint: "It changes the answers of calls, such as hiding phone numbers" },
  { kind: "watch", type: "watch", hint: "It runs after a call has worked, such as a message after a price change" },
];

const ON_CALLS: HandlerKind[] = ["policy", "transform", "watch"];

/** Why the reader cannot add one of a kind, or nothing. */
export function whyNotAdd({ handlers, add, max_per_kind: most = 0 }: HandlersOf, kind: HandlerKind, admin: boolean): string | undefined {
  const offer = add.find((o) => o.kind === kind);
  if (!offer || offer.allowed) return undefined;
  if (most > 0 && handlers.filter((h) => h.kind === kind).length >= most) return `This automation already has ${most}, which is the limit.`;
  if (!admin && kind === "endpoint") return "Only an administrator can add this endpoint. The owner can when the automation is in an application of theirs and only its first environment runs it";
  if (!admin && ON_CALLS.includes(kind)) return `Only an administrator can add a ${kind}, because it works on calls of other people`;
  return offer.reason;
}

const someOf = (names: string[]) => (names.length > 3 ? `${names.slice(0, 2).join(", ")} and ${names.length - 2} more` : names.join(", "));
const calls = ({ operations = [], connection = "" }: OfHandler) => `${operations.length ? someOf(operations) : "All calls"} on ${quoted(connection, 80)}`;

const NAMES: Record<HandlerType, (h: OfHandler) => string> = {
  schedule: (h) => saySchedule({ cron_spec: h.cron ?? "", timezone: h.timezone ?? "" }),
  endpoint: (h) => `/endpoints/${h.endpoint}${h.path ?? ""}`,
  form: (h) => `/forms/${h.endpoint}`,
  webhook: (h) => `Each event of ${quoted(h.source?.title || h.event_source || "", 80)}`,
  data: (h) => `Each new version of ${quoted(h.file_now?.name || h.file_name || "a deleted file", 100)}`,
  project: sayProject,
  policy: calls,
  transform: calls,
  watch: calls,
  integration: (h) => sayTask(h.operation),
};
/** What starts it, in words. */
export const nameOfHandler = (h: OfHandler): string => NAMES[h.type](h);

/** The page that people open: a form, or an endpoint that answers with a page. */
export const pageOf = (h: OfHandler): string | undefined => (h.type === "form" ? h.page_url : h.response_mode === "page" ? h.page_address : undefined);
export const addressOf = (h: OfHandler): string => pageOf(h) ?? `${h.url ?? ""}`;

export const isGone = (h: OfHandler): boolean => (h.type === "data" && !h.file_now) || (h.type === "webhook" && !h.source);

/** When it was at work last. */
export const lastOf = (h: OfHandler): string | undefined => h.runs?.last?.at ?? h.calls?.last;

/** The rights of the reader on one handler. */
export interface May {
  change: boolean;
  /** Nobody turns it on or off here, or the reader may not. */
  off: boolean;
  on: boolean;
  remove: boolean;
  why?: string;
}

const NOTHING = { change: false, off: false, on: false, remove: false };
const ALL: May = { change: true, off: true, on: true, remove: true };

/** Whether the form, or the file, that starts it is the reader's. */
const isOwn = (h: OfHandler, me: string) => (h.type === "webhook" ? h.source?.kind === "form" : h.file_now?.owner === me);

interface Reader {
  admin: boolean;
  me: string;
  /** What the portal lets them add to the automation. */
  add: HandlersOf["add"];
}

/** What the owner of the automation may do. Administrators may do everything. */
export function mayOf(h: OfHandler, { writes, ...reader }: Reader & { writes: boolean }): May {
  const may = ofOwner(h, reader);
  return writes ? may : { ...may, change: false };
}

/** An endpoint for signed-in people is the owner's while they may add one. */
const isOwnersEndpoint = (h: OfHandler, add: Reader["add"]) => h.type === "endpoint" && h.auth_mode === "authenticated" && add.some((o) => o.kind === "endpoint" && o.allowed);

/** What the owner of the automation adds and changes without an administrator. */
const OWNERS: ReadonlySet<OfHandler["type"]> = new Set(["schedule", "form", "project"]);

function ofOwner(h: OfHandler, { admin, me, add }: Reader): May {
  if (h.type === "integration") return NOTHING;
  if (admin || OWNERS.has(h.type) || isOwnersEndpoint(h, add)) return ALL;
  if (h.type === "endpoint" || isOnCalls(h.type)) return { ...NOTHING, why: "Only an administrator can change it" };
  return isOwn(h, me) ? ALL : { change: false, off: true, on: false, remove: true, why: h.enabled ? undefined : "Only an administrator can turn it on" };
}

/** Whether a planned time passed while the schedule was paused, so that it runs at once when it is on again. */
export function isDue({ row }: { row: ListedAutomation }, h: OfHandler): boolean {
  const next = row.schedules.find((s) => s.id === h.handler)?.next_run_at;
  return !h.enabled && next !== undefined && new Date(next).getTime() < Date.now();
}

/** "Next run: Monday at 7:00 AM" */
export function sayNextRun(h: OfHandler, here: Here): string {
  const read = readCron(h.cron ?? "", { lastDay: true });
  const at = h.next_run_at ? new Date(h.next_run_at).getTime() : "error" in read ? undefined : nextRuns(read, h.timezone || "UTC", Date.now(), 1)[0]?.at;
  return at === undefined ? "" : dayAndTime(at, here);
}

const low = (text: string) => text.replace(/^(Today|Tomorrow)/, (w) => w.toLowerCase());

/** When it starts next or was at work last, for the row. */
export function sayWhenOf(h: OfHandler, can: boolean, here: Here): string {
  if (h.type === "integration") return "";
  if (h.type === "schedule") return !h.enabled ? "Paused" : can ? `Next run ${low(sayNextRun(h, here))}` : "";
  const last = lastOf(h);
  if (last) return `${startsRuns(h.type) ? "Last started it" : "Last call"} ${sayWhen(new Date(last))}`;
  return startsRuns(h.type) ? "Has not started it yet" : "No calls yet";
}

export interface Around {
  row: ListedAutomation;
  full: FullAutomation;
  /** All handlers of the automation. */
  of: HandlersOf;
}

/** What the question before turning it off says. */
export function switchableOf(h: OfHandler, { row, of }: Around, may: May): Switchable {
  const others = of.handlers.filter((x) => x.enabled && x !== h && x.type !== "integration");
  return {
    id: h.handler, type: h.type, automation: row, what: nameOfHandler(h), on: h.enabled, fixed: h.type === "integration", due: isDue({ row }, h),
    used: h.enabled && h.calls?.total ? `${plural(h.calls.total, "call")} in the last ${h.calls.days === 1 ? "day" : `${h.calls.days} days`}.` : undefined,
    last: startsRuns(h.type) && others.length === 0,
    oneWay: !may.on,
  };
}

/** Why nothing starts the automation, whatever its handlers are. */
export const isBlocked = ({ full, of }: Around): boolean => !full.contract.enabled || of.handlers.some((h) => h.type !== "data" && h.cannot_run !== undefined);
