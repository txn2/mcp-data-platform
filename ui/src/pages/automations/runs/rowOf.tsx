import { ArrowUpRight, CircleStop, ClipboardCheck, Eye, EyeOff, ListFilter as OnlyIcon, Play } from "lucide-react";

import { isOpen, type useRuns } from "@/api/automations/runs";
import type { ListedRun, RunResult, StartedBy } from "@/api/automations/types";
import type { Action } from "@/components/ui/action-menu";
import type { ListColumn, ListFilter, ListRow } from "@/components/ui/list";
import { StatusMark } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { Quiet, TwoLines } from "../parts/cells";
import { linkTo, toAutomation, toRun, type Base } from "../routes";
import { OWNERS_ONLY, STARTED_BY, titleOf, type Navigate } from "../words";
import { hasFailed, isQuiet, RESULT, RESULTS, sayResult, sayTook, sayWhy } from "./runWords";
import { canLook } from "./useRunDoing";

type Names = (email: string) => string;
const startedAt = (r: ListedRun) => r.started_at ?? r.created_at;
const made = (r: ListedRun) => (r.files ? plural(r.files, "file") : "Nothing");

/** What each column says. A column is called what the server sorts by. */
export const columnsOf = (nameOf: Names, admin: boolean): ListColumn<ListedRun>[] => [
  { id: "result", label: "Result", text: (r) => [sayResult(r), sayWhy(r)].filter(Boolean).join(": "), cell: (r) => <TwoLines first={sayResult(r)} second={sayWhy(r)} tone={RESULT[r.result].tone} quiet={isQuiet(r)} />, width: 290 },
  { id: "started", label: "Started", text: (r) => sayWhen(new Date(startedAt(r))), cell: (r) => <When at={startedAt(r)} />, width: 146, order: "time" },
  { id: "took", label: "Took", text: (r) => sayTook(r) || "Did not start", cell: (r) => sayTook(r) || <Quiet>–<span className="sr-only">Did not start</span></Quiet>, width: 136, order: "amount", number: true },
  { id: "started_by", label: "Started by", text: (r) => STARTED_BY[r.started_by], width: 116 },
  ...(admin ? [{ id: "owner", label: "Owner", text: (r: ListedRun) => (r.automation.owner ? nameOf(r.automation.owner) : "No owner"), width: 130, order: "text" as const }] : []),
  { id: "files", label: "Made", text: made, cell: (r) => (r.files ? made(r) : <Quiet>Nothing</Quiet>), width: 90, order: "amount", number: true, hidden: true },
  { id: "version", label: "Version", text: (r) => sayCount(r.version), width: 80, order: "amount", number: true, hidden: true },
];

export interface RunRowDoing {
  base: Base;
  nameOf: Names;
  admin: boolean;
  go: Navigate;
  stop: (list: ListedRun[]) => void;
  look: (list: ListedRun[]) => void;
  again: (run: ListedRun) => void;
  /** Shows only the runs of this automation, or all others. Left out on the page of one. */
  only?: (automation: string) => void;
  hide?: (automation: string) => void;
}

/** What can be done with a run, wherever it is listed. */
export function runActions(r: ListedRun, d: Pick<RunRowDoing, "go" | "stop" | "look" | "again">): Action[] {
  const reason = r.can_change ? undefined : OWNERS_ONLY;
  const waits = r.result === "waiting";
  return [
    ...(r.request_id ? [{ id: "request", label: waits ? "Open the approval request" : "Open the approval", icon: ClipboardCheck, onSelect: () => d.go(`/approvals/${encodeURIComponent(r.request_id!)}`) }] : []),
    ...(isOpen(r.result) && !waits ? [{ id: "stop", label: "Stop the run…", icon: CircleStop, reason, onSelect: () => d.stop([r]) }] : []),
    ...(canLook(r) ? [{ id: "look", label: r.looked_at ? "Change the note…" : "Mark as looked at…", icon: Eye, reason, onSelect: () => d.look([r]) }] : []),
    ...(isOpen(r.result) ? [] : [{ id: "again", label: "Run again…", icon: Play, reason, onSelect: () => d.again(r) }]),
  ];
}


export function rowOf(r: ListedRun, d: RunRowDoing): ListRow {
  const to = toRun(r.automation.id, r.id, d.base);
  const loud = hasFailed(r) && !isQuiet(r);
  const { only, hide } = d;
  return {
    id: r.id,
    name: titleOf(r.automation),
    href: linkTo(to),
    onOpen: () => d.go(to),
    line: [
      <span key="result" className={loud ? "text-destructive" : undefined}><StatusMark tone={RESULT[r.result].tone} className="mr-1.5" />{sayResult(r)}</span>,
      sayWhen(new Date(startedAt(r))),
      sayTook(r),
      d.admin && r.automation.owner && d.nameOf(r.automation.owner),
      sayWhy(r),
    ].filter(Boolean),
    actions: [
      runActions(r, d),
      [{ id: "automation", label: "Open the automation", icon: ArrowUpRight, onSelect: () => d.go(toAutomation(r.automation.id, undefined, d.base)) }],
      [
        ...(only ? [{ id: "only", label: "Show only this automation", icon: OnlyIcon, onSelect: () => only(r.automation.id) }] : []),
        ...(hide ? [{ id: "hide", label: "Hide runs of this automation", icon: EyeOff, onSelect: () => hide(r.automation.id) }] : []),
      ],
    ].filter((g) => g.length > 0),
  };
}


export const resultFilter = (choices: ReturnType<typeof useRuns>["choices"]): ListFilter => {
  const place = (v: string) => RESULTS.indexOf(v as RunResult);
  return { id: "result", label: "Result", options: choices("result", (v) => RESULT[v as RunResult]?.word).sort((a, b) => place(a.value) - place(b.value)) };
};
export const startedByFilter = (choices: ReturnType<typeof useRuns>["choices"]): ListFilter => ({ id: "started_by", label: "Started by", options: choices("started_by", (v) => STARTED_BY[v as StartedBy]) });

export function filtersOf({ choices }: Pick<ReturnType<typeof useRuns>, "choices">, admin: boolean): ListFilter[] {
  return [
    { id: "when", label: "When", kind: "days", options: choices("when") },
    resultFilter(choices),
    { id: "automation", label: "Automation", options: choices("automation") },
    startedByFilter(choices),
    ...(admin ? [{ id: "owner", label: "Owner", options: choices("owner") }] : []),
  ];
}
