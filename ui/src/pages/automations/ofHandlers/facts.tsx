import type { ReactNode } from "react";

import type { OfHandler } from "@/api/automations/of";
import type { HandlerType } from "@/api/automations/types";
import { Person } from "@/components/patterns/Person";
import { ItemLink, When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { cityOf } from "@/lib/scheduleWords";
import { plural, sayCount } from "@/lib/values";
import { ACCESS, sayCaller } from "../endpoints/endpointWords";
import type { One } from "../page/useOne";
import { Few } from "../parts/Few";
import { nameOf as questionOf, sayDay, sayValue } from "../run/values";
import { linkTo } from "../routes";
import type { Navigate } from "../words";
import { toProject } from "@/pages/projects/words";
import { pageOf } from "./handlerWords";
import { PROJECT_EVENTS, sayOnlyWhen } from "./projectEvents";

// What is set for each kind of handler, as rows of its details (#3409 to #3414).

export type Row = [label: string, value: ReactNode];
export interface Ctx {
  one: One;
  /** Whether its code asks for the approval of a file. */
  asks?: "yes" | "no" | "library";
}

const link = (name: string, to: string, go: Navigate) => <ItemLink name={name} href={linkTo(to)} onOpen={() => go(to)} />;
const SHOWN = 5;

/** The first few of a list, one below the other. */
const Lines = ({ items }: { items: string[] }) => (
  <Few items={items} most={items.length === SHOWN + 1 ? items.length : SHOWN}>{(shown) => shown.map((t) => <span key={t} className="block wrap-anywhere">{t}</span>)}</Few>
);
const PERSONA = "persona:";
const sayPerson = (who: string, nameOf: (email: string) => string) => (who.startsWith(PERSONA) ? `Persona “${who.slice(PERSONA.length)}”` : nameOf(who));

const valuesOf = (h: OfHandler, { full }: One): ReactNode => {
  const { params = [] } = full.contract;
  const set = Object.entries(h.args ?? {});
  if (!set.length) return params.some((p) => !p.bind) ? "The usual values" : undefined;
  return <Lines items={set.map(([k, v]) => { const p = params.find((x) => x.name === k); return `${p ? questionOf(p) : k}: ${sayValue(v, p?.type)}`; })} />;
};

const schedule = (h: OfHandler, { one }: Ctx): Row[] => [
  ["Time zone", h.timezone && cityOf(h.timezone)],
  ["Last day", h.ends_on && sayDay(h.ends_on)],
  ["Values", valuesOf(h, one)],
];

function sayWaiting(waiting = 0, most = 100): string {
  return waiting === 0 ? "None" : `${plural(waiting, "event")}. At most ${sayCount(most)} can wait.`;
}

const webhook = (h: OfHandler, { one: { admin, go, id, base } }: Ctx): Row[] => {
  const { source: s } = h;
  if (!s) return [["Source", `“${h.event_source}”, which no longer exists`]];
  const skipped = `${base}/${encodeURIComponent(id)}/runs?${new URLSearchParams({ "f.handler": h.handler, "f.result": "skipped" })}`;
  return [
    ["Source", admin ? link(s.title || h.event_source!, `/admin/webhooks/${encodeURIComponent(h.event_source!)}`, go) : s.title || h.event_source],
    ["Waiting", sayWaiting(s.waiting)],
    ["Skipped", s.skipped ? <>{plural(s.skipped, "event")} in the last 7 days, because too many were waiting. {link("Show the skipped runs", skipped, go)}</> : "None in the last 7 days"],
  ];
};

const fileAddress = ({ kind, id }: NonNullable<OfHandler["file_now"]>) => `${kind === "asset" ? "/assets" : "/resources"}/${encodeURIComponent(id)}`;

function sayApprovers({ approvers = [] }: OfHandler, { one: { nameOf }, asks }: Ctx): ReactNode {
  if (approvers.length) return <Lines items={approvers.map((a) => sayPerson(a, nameOf))} />;
  return asks === "no" ? "No one. The code does not request approval." : "Administrators";
}

const data = (h: OfHandler, ctx: Ctx): Row[] => {
  const { file_now: f, last_version: last } = h;
  if (!f) return [["File", "It was deleted"]];
  return [
    ["File", <>{link(f.name, fileAddress(f), ctx.one.go)} <span className="block text-xs text-muted-foreground">{f.folder ? `In ${f.folder}` : f.kind === "asset" ? "Asset" : "Not in a folder"}{f.version && `. Version ${sayCount(f.version)}`}{f.saved_at && <>, <When at={f.saved_at} /></>}</span></>],
    ["Who approves a new version", sayApprovers(h, ctx)],
    ["Last version that started it", last ? <>Version {sayCount(last.version)}, <When at={last.at} /></> : `None yet.${f.version ? ` Version ${sayCount(f.version + 1)} will be the first.` : ""}`],
  ];
};

function sayAccess(h: OfHandler): ReactNode {
  const { callers = [], checked_methods: checked = [] } = h;
  if (h.auth_mode === "application") return "People who are signed in to the application";
  if (h.auth_mode === "public") return ACCESS.public.name;
  if (h.auth_mode === "bot_check") return `Anyone, after the bot check “${h.bot_check}”${checked.length ? `, which is required for ${checked.join(", ")}` : ""}`;
  if (callers.includes("*")) return h.type === "form" ? "Everyone who is signed in" : "Everyone who is signed in, and all API keys";
  return <Lines items={[...callers.map(sayCaller), callers.length ? "Administrators" : "Only administrators"]} />;
}

const hosts = (list: string[] = []) => list.map((x) => x.replace(/^https:\/\//, ""));

function sayLimits(h: OfHandler): string {
  const minute = [`${sayCount(h.rate_limit ?? 0)} requests from everyone`, h.auth_mode === "authenticated" && `${sayCount(h.caller_rate_limit ?? 0)} from one caller`, h.ip_rate_limit && `${sayCount(h.ip_rate_limit)} from one internet address`].filter(Boolean).join(", ");
  return `${plural(h.timeout_seconds ?? 0, "second")}, ${formatBytes(h.max_body_bytes ?? 0)} a request and ${formatBytes(h.max_memory_bytes ?? 0)} of memory. In a minute: ${minute}.`;
}

/** Only of an address that answers with a page of its own. */
function sayOthers(h: OfHandler): ReactNode {
  const others = [...new Set([h.page_cdns, h.page_frame_origins, h.page_connect_origins, h.page_form_origins].flatMap(hosts))];
  return others.length ? <Lines items={others} /> : "Nothing";
}

const sites = ({ allowed_origins: list = [] }: OfHandler): ReactNode => (list.length ? <Lines items={hosts(list)} /> : "None");
const tokens = (h: OfHandler): ReactNode => h.auth_mode === "application" && Boolean(h.token_audiences?.length) && <Lines items={h.token_audiences!} />;

const form = (h: OfHandler): Row[] => [
  ["Who can open it", sayAccess(h)],
  ["Also accepts tokens for", tokens(h)],
  ["Answers are kept in", h.form && <>The table <code className="font-mono text-code wrap-anywhere">{h.form.table}</code> of {h.form.connection}</>],
  ["Who may read encrypted answers", Boolean(h.decrypt_personas?.length) && <Lines items={[...h.decrypt_personas!.map((p) => `Persona “${p}”`), "Administrators"]} />],
  ["Websites that show it", sites(h)],
  ["Limits", sayLimits(h)],
];

const endpoint = (h: OfHandler): Row[] => {
  const page = pageOf(h) !== undefined;
  return [
    ["Address for programs", page && <span className="wrap-anywhere">{h.url}{h.path}</span>],
    ["Who can call it", sayAccess(h)],
    ["Also accepts tokens for", tokens(h)],
    ["Callers may do", h.methods?.join(", ")],
    ["It answers with", page ? "A web page" : "Data"],
    [`Websites that may ${page ? "show or " : ""}call it`, sites(h)],
    ["Uses from other websites", page && sayOthers(h)],
    ["Limits", sayLimits(h)],
  ];
};

const ON_FAILURE: Record<string, string> = { hold: "The call waits for an administrator", deny: "The call is refused", fail: "The call fails", original: "People get the answer unchanged" };

function sayPlan({ plan, plan_margin: more = 0 }: OfHandler): string {
  if (!plan) return "Decided for each call";
  return `Decided once for the whole run${more ? `. A second run may send ${more}% more` : ""}`;
}

const codes = (names: string[] = []) => <Lines items={names} />;

function sayConnection({ connection = "" }: OfHandler, { admin, go }: One): ReactNode {
  if (connection.includes("*")) return `All with a name like ${connection}`;
  return admin ? link(connection, `/admin/connections?q=${encodeURIComponent(connection)}`, go) : connection;
}

/** Whose calls it works on. */
function sayCallers({ personas = [], users = [] }: OfHandler, { nameOf }: One): ReactNode {
  const people = [...personas.map((p) => `Persona “${p}”`), ...users.map(nameOf)];
  return people.length ? <Lines items={people} /> : "Everyone";
}

/** The call waits for these two. */
const sayTime = (h: OfHandler): Row[] => [
  ["Longest time", plural((h.timeout_ms ?? 0) / 1000, "second")],
  ["If the code fails or takes too long", ON_FAILURE[h.on_failure ?? ""]],
];

/** What is said of one of the three kinds alone. */
const ofPolicy = (h: OfHandler): Row[] => [
  ["What is counted", h.items_path ? `Each entry of “${h.items_path}”` : "Each call as one"],
  ["When an automation makes the calls", sayPlan(h)],
  ...sayTime(h),
];
const ofTransform = (h: OfHandler): Row[] => [["Protected fields", h.protected?.length ? codes(h.protected) : "None"], ...sayTime(h)];

const onCalls = (own: (h: OfHandler) => Row[]) => (h: OfHandler, { one }: Ctx): Row[] => [
  ["Connection", sayConnection(h, one)],
  ["Operations", h.operations?.length ? codes(h.operations) : "Every call"],
  ["Only when", Boolean(h.conditions?.length) && codes(h.conditions!.map((c) => `${c.name} is ${c.equals}`))],
  ["It applies to", sayCallers(h, one)],
  ...own(h),
  ["Values for the code", Object.keys(h.args ?? {}).length > 0 && valuesOf(h, one)],
];

const project = (h: OfHandler, { one: { go } }: Ctx): Row[] => [
  ["Project", h.project ? link(h.project_name || h.project, toProject(h.project), go) : "Every project"],
  ["Sub-projects", h.project && (h.sub_projects ? "Included" : "Not included")],
  ["Starts when", <Lines key="events" items={PROJECT_EVENTS.filter((e) => h.events?.includes(e.value)).map((e) => e.label)} />],
  ["Only when", sayOnlyWhen(h)],
  ["What the code reads", <code key="code" className="font-mono text-code">run.project_event</code>],
];

export const FACTS_OF: Record<HandlerType, (h: OfHandler, ctx: Ctx) => Row[]> = { schedule, webhook, data, project, endpoint, form, policy: onCalls(ofPolicy), transform: onCalls(ofTransform), watch: onCalls(() => []), integration: () => [] };

/** Who added it and when. */
export const added = (h: OfHandler): Row => ["Added", <span key="a" className="inline-flex flex-wrap items-center gap-x-1.5"><When at={h.created_at} />{h.created_by && <> by <Person email={h.created_by} /></>}</span>];
