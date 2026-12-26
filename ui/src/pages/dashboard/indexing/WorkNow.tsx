import type { Indexing, IndexRun } from "@/api/admin/hooks/indexing";
import { ChartFrame } from "@/components/ui/chart";
import { StatusMark } from "@/components/ui/status";
import { plural, sayWhen } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { itemName, itemPath } from "./items";

type Go = (path: string) => void;

function Run({ run, says, goes, go }: { run: IndexRun; says: string; goes: boolean; go: Go }) {
  const path = itemPath({ ...run, id: run.item_id });
  return (
    <li className="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-2.5 border-t py-2 first:border-t-0">
      <StatusMark tone={goes ? "go" : "wait"} />
      <div className="min-w-0"><p className="line-clamp-2 font-medium wrap-anywhere">{path ? <InnerLink inText to={path} go={go}>{itemName(run)}</InnerLink> : itemName(run)}</p><p className="text-xs text-muted-foreground">{run.kind_name}. {says}</p></div>
    </li>
  );
}

/** What is being indexed at this moment, and what is about to be tried again. */
export function WorkNow({ work: { running, waiting, now, retrying, most_tries: most }, onNavigate }: { work: Indexing["work"]; onNavigate: Go }) {
  const busy = running + waiting;
  return (
    <ChartFrame title="Being indexed now" sub={busy > 0 && `${plural(running, "item")} now${waiting > 0 ? `, ${plural(waiting, "item")} waiting` : ""}`} height={180}>
      {busy === 0 ? <p className="text-muted-foreground">No items are waiting. New content is indexed within seconds.</p> : (
        <ul>
          {now.map((r) => <Run key={r.id} run={r} go={onNavigate} goes says={`${r.parts > 0 ? `${plural(r.parts, "part")} done, started` : "Started"} ${sayWhen(new Date(r.at))}`} />)}
          {retrying.map((r) => <Run key={r.id} run={r} go={onNavigate} goes={false} says={`${plural(r.tries, "failed attempt")}, next attempt ${r.next_at ? sayWhen(new Date(r.next_at)) : "soon"}. After ${most} attempts it is listed under “Not indexed”.`} />)}
        </ul>
      )}
    </ChartFrame>
  );
}
