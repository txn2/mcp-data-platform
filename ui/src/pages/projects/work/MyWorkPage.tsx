import { AlertTriangle, ListChecks } from "lucide-react";
import { useMyWork, WORK_STATES, type WorkItem, type WorkState } from "@/api/portal/hooks/work";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { StateIcon } from "./StateIcon";
import { RefusalToast, useMoves } from "./useMoves";
import { dueText, STATE_LABEL } from "./workModel";

type Nav = (path: string, opts?: { replace?: boolean }) => void;

// MyWorkPage is the open work assigned to the reader in every project they
// can open (#3261), late first, then what is due this week, then the rest.
// Its state changes here as on the board; nothing is sent to anyone.
export function MyWorkPage({ onNavigate }: { onNavigate: Nav }) {
  const { data, error, isLoading } = useMyWork();
  const all = data?.groups.flatMap((g) => g.items) ?? [];
  const moves = useMoves({ all });
  const open = (it: WorkItem) => onNavigate(`/projects/${encodeURIComponent(it.project)}/work/${encodeURIComponent(it.reference)}`);
  return (
    <div className="space-y-4">
      {data && data.count > 0 && <Summary count={data.count} late={data.late} due={data.due} />}
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
      )}
      {isLoading && <Loading />}
      {data && data.count === 0 && <Empty />}
      {data?.groups
        .filter((g) => g.items.length > 0)
        .map((g) => (
          <section key={g.key} aria-label={g.label} className="space-y-1.5">
            <h2 className={`flex items-center gap-1.5 text-sm font-semibold ${g.key === "late" ? "text-amber-700 dark:text-amber-400" : ""}`}>
              {g.key === "late" && <AlertTriangle className="size-3.5" aria-hidden="true" />}
              {g.label} <span className="font-normal text-muted-foreground">{g.items.length}</span>
            </h2>
            <ul className="divide-y rounded-md border">
              {g.items.map((it) => (
                <MyRow key={it.id} item={it} state={moves.shownState(it)} onState={(s) => moves.request(it, s)} onOpen={() => open(it)} />
              ))}
            </ul>
          </section>
        ))}
      {moves.dialog}
      <RefusalToast refusal={moves.refusal} onDismiss={moves.dismiss} onReload={moves.dismiss} />
    </div>
  );
}

function Summary({ count, late, due }: { count: number; late: number; due: number }) {
  const parts = [`${count} open`];
  if (late) parts.push(`${late} late`);
  if (due - late > 0) parts.push(`${due - late} due today`);
  return <p className="text-sm">{parts.join(" · ")}</p>;
}

function MyRow({ item, state, onState, onOpen }: { item: WorkItem; state: WorkState; onState: (s: WorkState) => void; onOpen: () => void }) {
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2.5 text-sm sm:flex-nowrap">
      <StateIcon state={state} />
      <span className="font-mono text-xs text-muted-foreground">{item.reference}</span>
      <button type="button" className="min-w-0 flex-1 basis-3/5 text-left hover:underline sm:basis-0 sm:truncate" onClick={onOpen}>
        {item.title}
      </button>
      <span className="w-full truncate text-xs text-muted-foreground sm:w-56">
        {item.project_name} / {item.epic_title}
      </span>
      <span className={`w-20 text-right font-mono text-xs ${item.late ? "text-amber-700 dark:text-amber-400" : "text-muted-foreground"}`}>{dueText(item.due)}</span>
      <select aria-label={`State of ${item.reference}`} className="h-8 rounded-md border bg-background px-2 text-xs" value={state} onChange={(e) => onState(e.target.value as WorkState)}>
        {WORK_STATES.map((s) => (
          <option key={s} value={s}>
            {STATE_LABEL[s]}
          </option>
        ))}
      </select>
    </li>
  );
}

function Loading() {
  return (
    <ul aria-label="Loading your work" aria-busy="true" className="divide-y rounded-md border">
      {[0, 1, 2, 3].map((n) => (
        <li key={n} className="flex items-center gap-3 px-3 py-3">
          <span className="h-3 w-12 animate-pulse rounded bg-muted" />
          <span className="h-3 flex-1 animate-pulse rounded bg-muted" />
          <span className="h-3 w-24 animate-pulse rounded bg-muted" />
        </li>
      ))}
    </ul>
  );
}

function Empty() {
  return (
    <div className="flex flex-col items-center gap-2.5 rounded-md border px-6 py-14 text-center">
      <ListChecks className="size-7 text-muted-foreground" aria-hidden="true" />
      <h2 className="text-base font-semibold">Nothing is assigned to you.</h2>
      <p className="max-w-prose text-sm text-muted-foreground">Work items assigned to you in any project appear here.</p>
    </div>
  );
}
