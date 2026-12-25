import { useInsightCounts } from "@/api/admin/hooks/dashboard";
import { useInsights, type Insight, type InsightKind } from "@/api/portal/hooks/insights";
import { Button } from "@/components/ui/button";
import { Breakdown } from "@/components/ui/chart-breakdown";
import { openHere } from "@/components/ui/list-name";
import { When } from "@/components/ui/values";
import { formatCount, total } from "@/lib/chart";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST } from "@/lib/list";
import { plural } from "@/lib/values";
import { insightPath, insightsPath } from "@/pages/knowledge/insights/address";
import { KIND } from "@/pages/knowledge/insights/words";
import { Part, Section, TWO } from "../Numbers";

const NEWEST = 5;
type Go = (path: string) => void;
const NEWEST_FIRST = { ...EMPTY_LIST, sort: { key: "found", dir: "desc" as const } };

function Insights({ onNavigate }: { onNavigate: Go }) {
  const { data, isPending, isError, refetch } = useInsightCounts();
  const all = total(Object.values(data?.by_status ?? {}));
  const rows = Object.entries(data?.by_category ?? {})
    .map(([key, value]) => ({ key, name: KIND[key as InsightKind]?.word ?? key, value }))
    .filter((r) => r.value > 0)
    .sort((a, b) => b.value - a.value);
  return (
    <Breakdown
      title="Knowledge Insights"
      sub={all > 0 ? `${plural(all, "insight")} since the beginning: ${formatCount(data!.total_pending)} waiting for review, ${formatCount(data!.by_status.applied ?? 0)} applied` : "Since the beginning"}
      loading={isPending}
      failed={isError}
      onRetry={() => void refetch()}
      rows={rows}
      none="Nobody has noted an insight yet."
      onOpen={(row) => onNavigate(insightsPath("everyone", { ...EMPTY_LIST, filters: { kind: [row.key!] } }))}
    />
  );
}

const Row = ({ insight: { id, name, kind, since }, onNavigate }: { insight: Insight; onNavigate: Go }) => {
  const path = insightPath(id, "review");
  return (
    <li className="border-t first:border-t-0">
      <a href={inBase(path)} onClick={openHere(() => onNavigate(path))} className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-4 rounded-md px-1 py-2 outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring max-md:min-h-13">
        <span className="min-w-0"><span className="line-clamp-2 text-link wrap-anywhere">{name}</span><span className="text-xs text-muted-foreground">{KIND[kind]?.word ?? kind}</span></span>
        <span className="text-xs text-muted-foreground"><When at={since} /></span>
      </a>
    </li>
  );
};

function Review({ onNavigate }: { onNavigate: Go }) {
  const list = useInsights(NEWEST_FIRST, "review");
  return (
    <Part title="Pending Review" sub={list.total > 0 && `${plural(list.total, "insight")} waiting, newest first`} loading={list.load === "loading"} failed={list.load === "failed"} onRetry={list.onAgain}>
      {list.rows.length === 0 ? <p className="text-muted-foreground">No insight waits for review.</p> : (
        <>
          <ul>{list.rows.slice(0, NEWEST).map((i) => <Row key={i.id} insight={i} onNavigate={onNavigate} />)}</ul>
          <Button type="button" variant="link" className="justify-self-start px-0" onClick={() => onNavigate(insightsPath("review"))}>{list.total > 1 ? `Review all ${formatCount(list.total)}` : "Review it"}</Button>
        </>
      )}
    </Part>
  );
}

/** What people found out about the data, and what waits for somebody to review it. */
export const Knowledge = ({ onNavigate }: { onNavigate: Go }) => (
  <Section title="Knowledge"><div className={TWO}><Insights onNavigate={onNavigate} /><Review onNavigate={onNavigate} /></div></Section>
);
