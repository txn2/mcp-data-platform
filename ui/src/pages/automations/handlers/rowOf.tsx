import { ArrowUpRight, Ban, Copy, List, Play } from "lucide-react";

import type { ListedHandler, useHandlers } from "@/api/automations/handlers";
import type { Action } from "@/components/ui/action-menu";
import type { ListColumn, ListFilter, ListRow } from "@/components/ui/list";
import { StatusMark } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import type { Tone } from "@/lib/status";
import { plural, sayWhen } from "@/lib/values";
import { Quiet, TwoLines } from "../parts/cells";
import type { Switchable } from "../parts/useOnOff";
import { ADMIN, linkTo, toAutomation, toHandler } from "../routes";
import { HANDLER, quoted, saySchedule, sayTask, titleOf, TYPES, type Navigate } from "../words";

type Names = (email: string) => string;

const calls = ({ source = "", operations = [] }: ListedHandler) => (operations.length > 0 ? `${operations.join(", ")} on ${quoted(source)}` : `All calls on ${quoted(source)}`);
/** What starts the automation, in words. */
export const sayWhat = (h: ListedHandler): string =>
  ({
    schedule: () => saySchedule({ cron_spec: h.cron_spec ?? "", timezone: h.timezone ?? "" }),
    endpoint: () => `/endpoints/${h.endpoint}`,
    form: () => `/forms/${h.endpoint}`,
    webhook: () => `Each event of ${quoted(h.source ?? "")}`,
    data: () => (h.file_gone ? "Each new version of a deleted file" : `Each new version of ${quoted(h.source ?? "")}`),
    project: () => `Something happens in ${h.source ? quoted(h.source) : "any project"}`,
    policy: () => calls(h),
    transform: () => calls(h),
    watch: () => calls(h),
    integration: () => sayTask(h.task),
  })[h.type]();

interface Said {
  word: string;
  tone: Tone;
  why?: string;
}

const eventsOf = (h: ListedHandler) => (h.type === "data" ? "version" : "event");

const STATE: Record<ListedHandler["state"], (h: ListedHandler) => Said> = {
  on: () => ({ word: "On", tone: "ok" }),
  off: (h) => ({ word: "Off", tone: "off", why: h.type === "schedule" ? "The schedule is paused" : undefined }),
  cannot_start: (h) => ({ word: "Cannot start it", tone: "bad", why: h.reason }),
  missed: (h) => ({ word: `${plural(h.missed?.count ?? 0, eventsOf(h))} did not start it`, tone: "warn", why: [h.missed && `Last one ${sayWhen(new Date(h.missed.last_at))}.`, h.reason].filter(Boolean).join(" ") }),
};
export const sayState = (h: ListedHandler): Said => STATE[h.state](h);

export const switchable = (h: ListedHandler): Switchable => ({ id: h.id, type: h.type, automation: h.automation, what: sayWhat(h), on: h.state !== "off", fixed: !h.can_turn_off, due: h.runs_on_resume });

export const columnsOf = (nameOf: Names): ListColumn<ListedHandler>[] => [
  { id: "type", label: "Type", text: (h) => HANDLER[h.type].name, width: 100 },
  { id: "automation", label: "Automation", text: (h) => titleOf(h.automation), width: 190, order: "text" },
  { id: "state", label: "State", text: (h) => [sayState(h).word, sayState(h).why].join(" "), cell: (h) => <TwoLines first={sayState(h).word} second={sayState(h).why} tone={sayState(h).tone} />, width: 230, order: "text" },
  { id: "owner", label: "Owner", text: (h) => nameOf(h.automation.owner), width: 130, order: "text" },
  { id: "added", label: "Added", text: (h) => (h.added_at ? sayWhen(new Date(h.added_at)) : "Unknown"), cell: (h) => (h.added_at ? <When at={h.added_at} /> : <Quiet>Unknown</Quiet>), width: 110, order: "time" },
  { id: "source", label: "Source, file or connection", text: (h) => h.source ?? "None", cell: (h) => h.source ?? <Quiet>None</Quiet>, width: 160, hidden: true },
];

export interface HandlerDoing {
  go: Navigate;
  nameOf: Names;
  turn: (list: Switchable[], on: boolean) => void;
}

function switchAction(h: ListedHandler, { turn }: HandlerDoing): Action {
  if (h.state === "off") return { id: "on", label: h.runs_on_resume ? "Turn on…" : "Turn on", icon: Play, onSelect: () => turn([switchable(h)], true) };
  return { id: "off", label: "Turn off…", icon: Ban, reason: h.can_turn_off ? undefined : "Change it in Settings, Integrations", onSelect: () => turn([switchable(h)], false) };
}

export function rowOf(h: ListedHandler, d: HandlerDoing): ListRow {
  const to = toHandler(h.automation.id, h.id, ADMIN);
  const { word, tone, why } = sayState(h);
  const address = h.type === "endpoint" || h.type === "form";
  return {
    id: h.id,
    name: sayWhat(h),
    href: linkTo(to),
    onOpen: () => d.go(to),
    line: [HANDLER[h.type].name, <span key="state" className={tone === "bad" ? "text-destructive" : undefined}><StatusMark tone={tone} className="mr-1.5" />{word}</span>, why, `Starts ${quoted(titleOf(h.automation), 70)}`, d.nameOf(h.automation.owner)].filter(Boolean),
    actions: [
      [
        ...(address ? [{ id: "address", label: "Copy the address", icon: Copy, onSelect: () => copyText(`${window.location.origin}${sayWhat(h)}`, "The address") }] : []),
        { id: "automation", label: "Open the automation", icon: ArrowUpRight, onSelect: () => d.go(toAutomation(h.automation.id, undefined, ADMIN)) },
        ...(h.state === "missed" ? [{ id: "missed", label: `Show the ${eventsOf(h)}s that did not start it`, icon: List, onSelect: () => d.go(to) }] : []),
      ],
      [switchAction(h, d)],
    ],
  };
}

const HOW: Record<string, string> = { on: "On", missed: "On, but some events did not start it", cannot_start: "On, but cannot start it", off: "Off" };

export function filtersOf({ choices }: Pick<ReturnType<typeof useHandlers>, "choices">): ListFilter[] {
  const place = (v: string) => TYPES.indexOf(v as (typeof TYPES)[number]);
  const kind = (v: string) => HANDLER[v as (typeof TYPES)[number]];
  return [
    { id: "type", label: "Type", options: choices("type", (v) => kind(v)?.name).map((o) => ({ ...o, help: kind(o.value)?.help })).sort((a, b) => place(a.value) - place(b.value)) },
    { id: "owner", label: "Owner", options: choices("owner") },
    { id: "state", label: "State", options: choices("state", (v) => HOW[v]) },
    { id: "source", label: "Source, file or connection", options: choices("source") },
    { id: "automation", label: "Automation", options: choices("automation") },
  ];
}
