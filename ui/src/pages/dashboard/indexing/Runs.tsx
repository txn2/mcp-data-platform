import * as React from "react";
import { DatabaseZap, ListFilter } from "lucide-react";

import { useIndexRuns, type IndexRun, type RunResult } from "@/api/admin/hooks/indexing";
import { ListPage, type ListColumn, type ListRow } from "@/components/ui/list";
import { dayColumn } from "@/components/ui/list-days";
import { Status } from "@/components/ui/status";
import type { Tone } from "@/lib/status";
import { inBase } from "@/lib/inApp";
import { useListAddress } from "@/lib/useListAddress";
import { plural } from "@/lib/values";
import type { TabProps } from "../DashboardPage";
import { itemName, itemPath } from "./items";

const TONES: Record<RunResult, Tone> = { succeeded: "ok", running: "go", pending: "wait", failed: "bad" };
const NONE = "None";

const Result = ({ run }: { run: IndexRun }) => <Status word={run.result_name} tone={TONES[run.result]} />;

const COLUMNS: ListColumn<IndexRun>[] = [
  dayColumn("at", "When", (r) => r.at),
  { id: "st", label: "Result", text: (r) => r.result_name, cell: (r) => <Result run={r} />, width: 110, order: "text" },
  { id: "why", label: "Why it failed", text: (r) => r.reason_name || NONE, width: 240 },
  { id: "kind", label: "Kind", text: (r) => r.kind_name, width: 130, order: "text" },
  { id: "by", label: "Why it ran", text: (r) => r.trigger_name, width: 200 },
  { id: "tries", label: "Tries", text: (r) => plural(r.tries, "try", "tries"), width: 84, order: "amount", number: true },
];

const rowOf = (r: IndexRun, go: (path: string) => void): ListRow => {
  const path = itemPath({ ...r, id: r.item_id });
  return {
    id: String(r.id),
    name: itemName(r),
    ...(path && { href: inBase(path), onOpen: () => go(path) }),
    line: [<Result key="st" run={r} />, r.kind_name, r.reason_name || r.trigger_name],
    only: r.item_id ? [{ filter: "item", value: `${r.kind}/${r.item_id}`, label: "Only runs of this item", icon: ListFilter }] : [],
  };
};

/** What an item is called, from one of its runs. */
function nameOf(key: string, runs: IndexRun[]): string {
  const run = runs.find((r) => `${r.kind}/${r.item_id}` === key);
  return run ? itemName(run) : "One item";
}

/** Each time something was indexed. `asked` counts how often something above led here. */
export function Runs({ currentPath, onNavigate, asked }: TabProps & { asked: number }) {
  const [state, onState] = useListAddress(currentPath, onNavigate);
  const list = useIndexRuns(state);
  const box = React.useRef<HTMLDivElement>(null);
  React.useEffect(() => {
    if (asked === 0) return;
    box.current?.scrollIntoView?.({ block: "start" });
    box.current?.focus({ preventScroll: true });
  }, [asked]);
  // Only a link and a row's menu set it, so it has no button of its own.
  const item = state.filters.item ?? [];
  return (
    <div ref={box} tabIndex={-1} className="scroll-mt-4 outline-none max-md:scroll-mt-20">
      <ListPage
        {...list}
        within
        title="Every run"
        nouns={["run", "runs"]}
        icon={DatabaseZap}
        intro="Each time something was indexed."
        state={state}
        onState={onState}
        startSort={{ key: "at", dir: "desc" }}
        ranked={false}
        nameSorts={false}
        columns={COLUMNS}
        rowOf={(r) => rowOf(r, onNavigate)}
        wraps
        atLeast={list.total >= 10_000}
        allAtLeast={(list.all ?? 0) >= 10_000}
        filters={[
          { id: "kind", label: "Kind", options: list.choices("kind") },
          { id: "st", label: "Result", options: list.choices("st") },
          { id: "why", label: "Why it failed", options: list.choices("why") },
          { id: "by", label: "Why it ran", options: list.choices("by") },
          { id: "at", label: "When", kind: "days", options: list.choices("at") },
          ...(item.length > 0 ? [{ id: "item", label: "Item", options: item.map((value) => ({ value, label: nameOf(value, list.rows) })) }] : []),
        ]}
        searchLabel="Search by name"
        empty="When something is saved or changed, it is indexed and listed here."
      />
    </div>
  );
}
