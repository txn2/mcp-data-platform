import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { findRuns, useRuns } from "@/api/automations/runs";
import type { ListedRun } from "@/api/automations/types";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet } from "@/components/ui/sheet";
import { EMPTY_LIST } from "@/lib/list";
import type { PickItem, PickSource } from "@/lib/picker";
import { sayCount, sayDateAndHour } from "@/lib/values";
import { sayResult, sayWhy } from "../runs/runWords";
import { STARTED_BY, titleOf } from "../words";
import type { One } from "../page/useOne";

const NONE = "none";
const MORE = "more";
const NEWEST = 8;

const labelOf = (r: ListedRun) => `${sayDateAndHour(new Date(r.started_at ?? r.created_at))}, ${sayResult(r).toLowerCase()}`;
const underOf = (r: ListedRun) => [`${STARTED_BY[r.started_by]}, version ${sayCount(r.version)}`, sayWhy(r)].filter(Boolean).join(". ");

/** A run is shown on the steps only when it began. */
const began = (r: ListedRun) => r.result !== "skipped" && r.result !== "queued" && r.result !== "skipped_backlog";

function AnyRun({ one, onChoose, onClose }: { one: One; onChoose: (run: string) => void; onClose: () => void }) {
  const [item, setItem] = useState<PickItem | null>(null);
  const qc = useQueryClient();
  const source: PickSource = {
    word: ["run", "runs"],
    placeholder: "Search by day, result or error",
    search: async (q, signal) => {
      const found = await findRuns(qc, one.id, q, signal);
      return { items: found.items.filter(began).map((r) => ({ id: r.id, name: labelOf(r), detail: underOf(r) })), total: found.total };
    },
  };
  const send = () => {
    if (!item) return;
    onClose();
    onChoose(item.id);
  };
  return (
    <Sheet open kind="small" title="Show a run on the steps" about={titleOf(one.row)} dirty={false} onClose={onClose} onSubmit={send} footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">Show</Button></>}>
      <PickOneField label="Run" required missing="Choose a run." source={source} known={item ? [item] : []} value={item?.id ?? null} onChange={(_, chosen) => setItem(chosen)} />
    </Sheet>
  );
}

/** Chooses the run that is shown on the steps: one of the newest, or any other. */
export function ChooseRun({ one, run, chosen, onChoose }: { one: One; run?: string; /** The chosen run, when it is known. */ chosen?: ListedRun; onChoose: (run: string | null) => void }) {
  const [asks, setAsks] = useState(false);
  const newest = useRuns(EMPTY_LIST, one.id).rows.filter(began).slice(0, NEWEST);
  const shown = chosen && !newest.some((r) => r.id === chosen.id) ? [chosen, ...newest] : newest;
  const known = !run || shown.some((r) => r.id === run);
  const change = (to: string) => (to === MORE ? setAsks(true) : onChoose(to === NONE ? null : to));
  return (
    <>
      <Select value={run ?? NONE} onValueChange={change}>
        <SelectTrigger aria-label="Run to show" className="max-w-full min-w-0"><SelectValue /></SelectTrigger>
        <SelectContent>
          <SelectItem value={NONE}>No run</SelectItem>
          {shown.map((r) => <SelectItem key={r.id} value={r.id}>{labelOf(r)}</SelectItem>)}
          {!known && <SelectItem value={run!}>The run that you opened</SelectItem>}
          <SelectItem value={MORE}>Choose another run…</SelectItem>
        </SelectContent>
      </Select>
      {asks && <AnyRun one={one} onChoose={onChoose} onClose={() => setAsks(false)} />}
    </>
  );
}
