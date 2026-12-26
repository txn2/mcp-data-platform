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
  { key: "full", name: "Contents", says: "Search reads the details and what is in the file." },
  { key: "metadata", name: "Details only", says: "Search reads name, description, folder and tags." },
  { key: "none", name: "Not indexed", says: "Search finds only the folder. The file is listed there." },
];

function sayLast(run: RulesRun | undefined): string {
  if (!run) return "Never done yet.";
  if (!run.finished_at) return `Started ${sayWhen(new Date(run.started_at))}. You can leave this page.`;
  if (run.error) return `The last time it stopped: ${run.error}. Files it had not reached are as before.`;
  return `Last done ${sayDate(new Date(run.finished_at))}${run.result ? `: ${plural(run.result.examined, "file")} checked, ${formatCount(run.result.changed)} changed` : ""}.`;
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
      setFailed(`Nothing was started: ${whyNot(e)}`);
    }
  };
  return (
    <ConfirmDialog
      open onOpenChange={(open) => { if (!open) onClose(); }} title="Apply the rules again?" confirmLabel="Apply the rules" error={failed} onConfirm={run}
      description={
        <div className="grid gap-2">
          <p>The platform goes through all {plural(total, "resource")} and applies the rules of today.</p>
          <p><b className="font-semibold">If the rules now say “Details only” or “Not indexed” for a file, search no longer finds it by what is in it.</b> The files themselves stay as they are.</p>
          <p>It does not touch a file if someone chose how it is searched.</p>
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
      <p className="text-xs text-muted-foreground">{total === 0 ? "No resource has been saved yet." : `Chosen by the person or program that saved it: ${formatCount(counts.explicit)}. Text kept for search: ${formatBytes(counts.content_bytes)}. Folders that search can find: ${formatCount(counts.folders)}.`}</p>
      {why && <p className="text-xs text-muted-foreground">{why}</p>}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Button type="button" variant="outline" busy={running && "Applying the rules…"} disabled={total === 0} onClick={() => setAsking(true)}>Apply the rules again…</Button>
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
    <ChartFrame title="How resources are searched" sub="Whoever saves a file can choose. For the others, the rules of the platform decide." height={180} loading={isPending} failed={isError && !data} onRetry={() => void refetch()}>
      {data && <Counts data={data} />}
    </ChartFrame>
  );
}
