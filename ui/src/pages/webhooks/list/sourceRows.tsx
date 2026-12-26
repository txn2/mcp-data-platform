import { Ban, Bell, ChartColumn, ClipboardList, Copy, Pencil, Play, Power, Table2 } from "lucide-react";

import type { ListedSource, useSources } from "@/api/admin/hooks/webhookList";
import type { Action } from "@/components/ui/action-menu";
import type { ListColumn, ListFilter, ListRow } from "@/components/ui/list";
import { Status } from "@/components/ui/status";
import { Count, When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { formatBytes } from "@/lib/format";
import { inBase } from "@/lib/inApp";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { addressOf, KINDS, kindLabel, sayAnswered, sayMinutes, sourceAt, stateLabel, STATES, tableAt, toneOf, whatOf, whyOf } from "../words";
import { refusedOf, requestsOf } from "./address";

// The columns, rows and filters of the list of webhook sources (#3490).

const none = (word: string) => <span className="text-muted-foreground">{word}</span>;
const sayStarts = ({ automations }: ListedSource) => {
  if (automations.length === 0) return "Nothing";
  return automations.length === 1 ? automations[0]!.name : plural(automations.length, "automation");
};
const sayProjects = ({ projects }: ListedSource) => (projects.length > 1 ? plural(projects.length, "project") : (projects[0]?.name ?? "None"));
const sayState = (s: ListedSource) => [STATES[s.state].word, whyOf(s)].filter(Boolean).join(": ");
const answered = (s: ListedSource) => (s.answered_ms === null ? "Not measured" : sayAnswered(s.answered_ms));
const told = (s: ListedSource) => (s.silent_after_minutes ? `After ${sayMinutes(s.silent_after_minutes)}` : "Nobody");

/** How a source stands, and why. */
export function SourceState({ source }: { source: ListedSource }) {
  const why = whyOf(source);
  return (
    <div className="grid min-w-0">
      <Status word={STATES[source.state].word} tone={toneOf(source)} />
      {why && <span className="text-xs wrap-anywhere text-muted-foreground">{why}</span>}
    </div>
  );
}

const number = (n: number) => (n ? <Count n={n} /> : none("None"));

export const COLUMNS: ListColumn<ListedSource>[] = [
  { id: "state", label: "State", text: sayState, cell: (s) => <SourceState source={s} />, width: 180, order: "text" },
  { id: "last_event", label: "Last event", text: (s) => (s.last_event_at ? sayWhen(new Date(s.last_event_at)) : "Never"), cell: (s) => (s.last_event_at ? <When at={s.last_event_at} /> : none("Never")), width: 125, order: "time" },
  { id: "accepted", label: "Events in 24 hours", text: (s) => (s.accepted_24h ? sayCount(s.accepted_24h) : "None"), cell: (s) => number(s.accepted_24h), width: 125, order: "amount", number: true },
  { id: "refused", label: "Refused in 24 hours", text: (s) => (s.refused_24h ? sayCount(s.refused_24h) : "None"), cell: (s) => number(s.refused_24h), width: 130, order: "amount", number: true },
  { id: "starts", label: "Starts", text: sayStarts, cell: (s) => (s.automations.length ? <span className="line-clamp-2 wrap-anywhere" title={s.automations.map((a) => a.name).join(", ").slice(0, 300)}>{sayStarts(s)}</span> : none("Nothing")), width: 160 },
  { id: "answered", label: "Answered within", text: answered, cell: (s) => (s.answered_ms === null ? none("Not measured") : answered(s)), width: 130, order: "amount", hidden: true },
  { id: "silent_after", label: "Told when silent", text: told, cell: (s) => (s.silent_after_minutes ? told(s) : none("Nobody")), width: 140, order: "amount", hidden: true },
  { id: "table", label: "Table", text: (s) => s.table, width: 200, hidden: true },
  { id: "bytes", label: "Stored", text: (s) => (s.bytes ? formatBytes(s.bytes) : "Nothing"), cell: (s) => (s.bytes ? formatBytes(s.bytes) : none("Nothing")), width: 130, order: "amount", number: true, hidden: true },
  { id: "projects", label: "Projects", text: sayProjects, width: 140, hidden: true },
];

/** What can be done from a row. */
export interface RowDoing {
  go: (path: string) => void;
  silence: (s: ListedSource) => void;
  off: (s: ListedSource) => void;
  on: (s: ListedSource) => void;
}

function lineOf(s: ListedSource): string[] {
  const state = sayState(s);
  return [
    state,
    ...(s.state === "receiving" && s.last_event_at ? [`last event ${sayWhen(new Date(s.last_event_at))}`] : []),
    ...(s.accepted_24h ? [`${plural(s.accepted_24h, "event")} in 24 hours`] : []),
    ...(s.refused_24h && s.state !== "silent" ? [`${sayCount(s.refused_24h)} refused`] : []),
  ];
}

const editing = (s: ListedSource, go: RowDoing["go"]): Action =>
  s.form && !s.form.gone
    ? { id: "form", label: "Open the form", icon: ClipboardList, onSelect: () => go(`/automations/${encodeURIComponent(s.form!.script_id)}/handlers`) }
    : { id: "edit", label: "Edit", icon: Pencil, onSelect: () => go(sourceAt(s.name, "edit")) };

export function rowOf(s: ListedSource, { go, silence, off, on }: RowDoing): ListRow {
  return {
    id: s.name,
    name: s.name,
    href: inBase(sourceAt(s.name)),
    onOpen: () => go(sourceAt(s.name)),
    under: whatOf(s),
    line: lineOf(s),
    actions: [
      [
        ...(s.kind === "http" ? [{ id: "address", label: "Copy the address", icon: Copy, onSelect: () => copyText(addressOf(s.name), "The address") }] : []),
        { id: "requests", label: "See its requests", icon: ChartColumn, onSelect: () => go(requestsOf(s.name)) },
        { id: "refused", label: "See what was refused", icon: Ban, onSelect: () => go(refusedOf(s.name, s.refused_24h ? undefined : { key: "7d" })) },
        { id: "table", label: "Open its table", icon: Table2, reason: s.last_event_at ? undefined : "It has no events yet.", onSelect: () => go(tableAt(s.table)) },
      ],
      [
        editing(s, go),
        { id: "silence", label: "When it is silent…", icon: Bell, reason: s.enabled ? undefined : "It is turned off.", onSelect: () => silence(s) },
        ...(s.enabled ? [] : [{ id: "on", label: "Turn on", icon: Play, reason: s.waits_for ? "It waits for its password." : undefined, onSelect: () => on(s) }]),
      ],
    ],
    destructive: s.enabled ? [{ id: "off", label: "Turn off…", icon: Power, onSelect: () => off(s) }] : undefined,
  };
}

const ORDER = Object.keys(STATES);
type Choices = Pick<ReturnType<typeof useSources>, "choices">;

export const filtersOf = (list: Choices): ListFilter[] => [
  { id: "state", label: "State", options: list.choices("state", stateLabel).sort((a, b) => ORDER.indexOf(a.value) - ORDER.indexOf(b.value)).map((o) => ({ ...o, help: STATES[o.value as ListedSource["state"]]?.help })) },
  { id: "kind", label: "Kind", options: list.choices("kind", kindLabel).map((o) => ({ ...o, help: KINDS[o.value as ListedSource["kind"]]?.help })) },
  { id: "refused", label: "Refused in 24 hours", kind: "only", options: list.choices("refused").filter((o) => o.value === "yes") },
  { id: "attention", label: "Need attention", kind: "only", options: list.choices("attention").filter((o) => o.value === "yes") },
  { id: "project", label: "Project", options: list.choices("project", (v) => (v === "none" ? "No project" : undefined)) },
];

