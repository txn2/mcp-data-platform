import * as React from "react";

import { useApplyRules, useResourceSearch, type ResourceSearch, type RulesRun } from "@/api/admin/hooks/indexing";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { ChartFrame } from "@/components/ui/chart";
import { formatCount } from "@/lib/chart";
import { whyNot } from "@/lib/discussion";
import { formatBytes } from "@/lib/format";
import { plural, sayDate, sayWhen } from "@/lib/values";

const WAYS: { key: "full" | "metadata" | "none"; name: string; says: string }[] = [
  { key: "full", name: "Contents", says: "Search uses the details and the content of the file." },
  { key: "metadata", name: "Details only", says: "Search uses the name, description, folder and tags." },
  { key: "none", name: "Not indexed", says: "Search finds only the folder that contains the file." },
];

function sayLast(run: RulesRun | undefined): string {
  if (!run) return "Not run yet.";
  if (!run.finished_at) return `Started ${sayWhen(new Date(run.started_at))}. You can leave this page.`;
  if (run.error) return `The last run stopped: ${run.error}. The remaining files were not changed.`;
  return `Last run ${sayDate(new Date(run.finished_at))}${run.result ? `: ${plural(run.result.examined, "file")} checked, ${formatCount(run.result.changed)} changed` : ""}.`;
}

function Question({ total, onClose }: { total: number; onClose: () => void }) {
  const apply = useApplyRules();
  const [failed, setFailed] = React.useState("");
  const run = async () => {
    setFailed("");
    try {
      await apply.mutateAsync();
      onClose();
    } catch (e) {
      setFailed(`The run could not be started: ${whyNot(e)}`);
    }
  };
  return (
    <ConfirmDialog
      open onOpenChange={(open) => { if (!open) onClose(); }} title="Apply the rules again?" confirmLabel="Apply rules" error={failed} onConfirm={run}
      description={
        <div className="grid gap-2">
          <p>The current rules are applied to all {plural(total, "resource")}.</p>
          <p><b className="font-semibold">Files that the current rules set to “Details only” or “Not indexed” can no longer be found by their content.</b> The files are not changed.</p>
          <p>Files with an individual search setting are not changed.</p>
        </div>
      }
    />
  );
}

function Counts({ data: { counts, last_run: run, no_index_reason: why } }: { data: ResourceSearch }) {
  const [asking, setAsking] = React.useState(false);
  const total = counts.full + counts.metadata + counts.none;
  const running = Boolean(run && !run.finished_at);
  return (
    <>
      <dl className="grid gap-x-6 gap-y-3 sm:grid-cols-3">
        {WAYS.map(({ key, name, says }) => <div key={key}><dt className="text-xs text-muted-foreground">{name}</dt><dd><b className="text-lg font-semibold tabular-nums">{formatCount(counts[key])}</b><span className="block text-xs text-muted-foreground">{says}</span></dd></div>)}
      </dl>
      <p className="text-xs text-muted-foreground">{total === 0 ? "No resources yet." : `Set individually: ${formatCount(counts.explicit)}. Text stored for search: ${formatBytes(counts.content_bytes)}. Indexed folders: ${formatCount(counts.folders)}.`}</p>
      {why && <p className="text-xs text-muted-foreground">{why}</p>}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Button type="button" variant="outline" busy={running && "Applying the rules…"} disabled={total === 0} onClick={() => setAsking(true)}>Apply rules again…</Button>
        <span role="status" className={run?.error ? "text-xs text-destructive" : "text-xs text-muted-foreground"}>{sayLast(run)}</span>
      </div>
      {asking && <Question total={total} onClose={() => setAsking(false)} />}
    </>
  );
}

/** How much of the resources search reads: all of it, the details, or nothing. */
export function ResourceRules() {
  const { data, isPending, isError, refetch } = useResourceSearch(true);
  return (
    <ChartFrame title="Resource indexing" sub="The search setting can be chosen for each file. Otherwise the rules of the platform apply." height={180} loading={isPending} failed={isError && !data} onRetry={() => void refetch()}>
      {data && <Counts data={data} />}
    </ChartFrame>
  );
}
