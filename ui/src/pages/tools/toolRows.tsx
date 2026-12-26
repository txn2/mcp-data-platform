import { Copy, Eye, EyeOff, History, Play } from "lucide-react";

import type { ToolRow, ToolsAnswer, useToolList } from "@/api/admin/hooks/tools";
import type { ListColumn, ListFilter, ListRow } from "@/components/ui/list";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { toolPath } from "@/lib/toolPath";
import { plural, sayCount } from "@/lib/values";
import { callsPath } from "@/pages/dashboard/address";
import { EffectMark, StandingMark } from "./ToolMarks";
import { effectOf, FILE_SAYS, sayConnection, sayPersonas, standing, STATUS_HELP, titleOf } from "./words";

// The columns, rows and filters of the list of tools (#3441).

const NOT_KNOWN = <span className="text-muted-foreground">Not known</span>;
const NONE = <span className="text-muted-foreground">None</span>;

const DAY = "24h";

export function columnsOf({ counted, personas_total }: Pick<ToolsAnswer, "counted" | "personas_total">): ListColumn<ToolRow>[] {
  const number = (id: "calls" | "failed", label: string): ListColumn<ToolRow> => ({
    id, label, width: 84, order: "amount", number: true,
    text: (t) => (counted ? (t[id] ? sayCount(t[id]) : "None") : "Not known"),
    cell: (t) => (counted ? t[id] ? sayCount(t[id]) : NONE : NOT_KNOWN),
  });
  return [
    { id: "code", label: "Name for assistants", text: (t) => t.name, cell: (t) => <code title={t.name} className="block truncate text-code">{t.name}</code>, width: 176, order: "text" },
    { id: "st", label: "Status", text: standing, cell: (t) => <StandingMark tool={t} />, width: 116, order: "text" },
    { id: "effect", label: "What it can do", text: (t) => effectOf(t.effect)?.word ?? "", cell: (t) => <EffectMark effect={t.effect} />, width: 182, order: "text" },
    number("calls", "Calls"),
    number("failed", "Failed"),
    { id: "people", label: "Personas", text: (t) => sayPersonas(t.personas, personas_total), width: 90, order: "amount" },
    { id: "conn", label: "Connection", text: sayConnection, width: 150, order: "text" },
    { id: "kind", label: "Kind", text: (t) => t.kind_name, width: 150, order: "text", hidden: true },
    { id: "desc", label: "Description", text: (t) => t.description || "None", cell: (t) => (t.description ? <span title={t.description.slice(0, 300)} className="block truncate">{t.description}</span> : NONE), width: 260, order: "text" },
  ];
}

export interface RowDoing {
  counted: boolean;
  readOnly: boolean;
  go: (path: string) => void;
  hide: (tool: ToolRow) => void;
  show: (tool: ToolRow) => void;
}

/** Why it cannot be shown from the list. */
function whyNotShown({ hidden }: ToolRow, readOnly: boolean) {
  if (readOnly) return FILE_SAYS;
  return hidden?.why === "name" ? undefined : "A rule hides it. Open the tool to see the rule";
}

const sayCalls = ({ calls, failed }: ToolRow) => (calls ? `${plural(calls, "call")}${failed ? `, ${sayCount(failed)} failed` : ""}` : "No calls");

export const rowOf = (t: ToolRow, { counted, readOnly, go, hide, show }: RowDoing): ListRow => ({
  id: t.name,
  name: titleOf(t),
  href: inBase(toolPath(t.name)),
  onOpen: () => go(toolPath(t.name)),
  line: [
    ...(standing(t) === "Shown" ? [] : [<StandingMark key="st" tool={t} />]),
    <code key="name" className="text-code wrap-anywhere">{t.name}</code>,
    effectOf(t.effect)?.word,
    ...(counted ? [sayCalls(t)] : []),
  ],
  actions: [
    [
      { id: "name", label: "Copy the name for assistants", icon: Copy, onSelect: () => copyText(t.name, "The name") },
      { id: "try", label: "Try it", icon: Play, onSelect: () => go(toolPath(t.name, "try")) },
      ...(counted ? [{ id: "calls", label: "See its calls", icon: History, onSelect: () => go(callsPath(DAY, { tool: t.name })) }] : []),
    ],
    [t.hidden
      ? { id: "show", label: "Show to assistants", icon: Eye, reason: whyNotShown(t, readOnly), onSelect: () => show(t) }
      : { id: "hide", label: "Hide from assistants…", icon: EyeOff, reason: readOnly ? FILE_SAYS : undefined, onSelect: () => hide(t) }],
  ],
});

type Choices = Pick<ReturnType<typeof useToolList>, "choices">;

export const filtersOf = (list: Choices, counted: boolean): ListFilter[] => [
  { id: "st", label: "Status", options: list.choices("st").map((o) => ({ ...o, help: STATUS_HELP[o.value] })) },
  { id: "effect", label: "What it can do", options: list.choices("effect").map((o) => ({ ...o, help: effectOf(o.value)?.help })) },
  { id: "kind", label: "Kind", options: list.choices("kind") },
  { id: "conn", label: "Connection", options: list.choices("conn") },
  { id: "persona", label: "Persona that may use it", options: list.choices("persona") },
  ...(counted ? [{ id: "use", label: "Calls", options: list.choices("use").map((o) => ({ ...o, help: "In the last 24 hours" })) }] : []),
];
