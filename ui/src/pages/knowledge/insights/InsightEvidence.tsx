import { useInsightPages, useInsightTables, type InsightDetail, type RelatedPage, type TableNow } from "@/api/portal/hooks/insights";
import { useNames } from "@/api/portal/hooks/names";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, Note } from "@/components/ui/say";
import { Fact, Facts, ItemLink } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { plural, sayCount, sayDate, sayWhen } from "@/lib/values";
import { Few } from "../parts/Few";
import { Lines, RefLink } from "../parts/RefLink";
import type { Navigate } from "../parts/KnowledgeFrame";
import { iconOf } from "../parts/targets";
import { Part } from "../parts/ThingPage";
import { saySuggested } from "./words";

function Later({ what, onAgain }: { what: string; onAgain: () => void }) {
  return <Note tone="warn"><b>{what}</b> You can decide all the same. <Button type="button" variant="link" className="px-0" onClick={onAgain}>Try again</Button></Note>;
}

function sayTable({ state, rows, deleted_at: gone }: TableNow): string {
  if (state === "deleted") return gone ? `It was deleted on ${sayDate(new Date(gone))}` : "It was deleted";
  if (state === "unknown") return "It could not be looked at";
  return rows === undefined ? "Exists" : `Exists, with about ${sayCount(rows)} rows`;
}

const Hidden = ({ count }: { count: number }) => (count > 0 ? <p className="text-muted-foreground">And {plural(count, "table")} you cannot open.</p> : null);

function TablesNow({ insight, onNavigate }: { insight: InsightDetail; onNavigate: Navigate }) {
  const { data, isError, refetch } = useInsightTables(insight.id, true);
  if (isError) return <Later what="The tables could not be looked at." onAgain={() => void refetch()} />;
  if (!data) return <Loading label="Looking at the tables"><LoadingRows rows={2} /></Loading>;
  const { different } = data;
  return (
    <>
      {different && <Note tone="warn"><b>One number is different now.</b> The insight says {sayCount(different.said)} rows. The table {different.table.name} has about {sayCount(different.now)}. You can still approve it.</Note>}
      <Few items={data.items}>
        {(shown) => <Lines label="Tables">{shown.map((t) => <li key={t.reference} className="grid gap-0.5"><RefLink reference={t.reference} name={t.name} kind="table" onNavigate={onNavigate} /><span className="text-muted-foreground">{sayTable(t)}</span></li>)}</Lines>}
      </Few>
      <Hidden count={data.hidden} />
    </>
  );
}

/** The tables it is about. A reviewer sees what they hold now. */
export function RelatedTables({ insight, looking, onNavigate }: { insight: InsightDetail; looking: boolean; onNavigate: Navigate }) {
  const { tables, hidden_tables: hidden, columns } = insight;
  if (tables.length + hidden === 0) return null;
  return (
    <Part title={looking ? "Related tables, with current values" : "What it is about"}>
      {looking
        ? <TablesNow insight={insight} onNavigate={onNavigate} />
        : <><Few items={tables}>{(shown) => <Lines label="Tables">{shown.map((t) => <li key={t.reference}><RefLink reference={t.reference} name={t.name} kind="table" onNavigate={onNavigate} /></li>)}</Lines>}</Few><Hidden count={hidden} /></>}
      {columns.length > 0 && (
        <>
          <h3 className="mt-1 font-medium">Columns</h3>
          <Few items={columns} limit={5}>{(shown) => <Facts>{shown.map((c) => <Fact key={`${c.urn} ${c.column}`} label={<span className="font-mono text-code wrap-anywhere">{c.column}</span>}>{c.relevance}</Fact>)}</Facts>}</Few>
        </>
      )}
    </Part>
  );
}

function PageLine({ page, by, onNavigate }: { page: RelatedPage; by: string; onNavigate: Navigate }) {
  const path = `/knowledge/pages/${encodeURIComponent(page.id)}`;
  const text = [page.heading && `**${page.heading.replace(/[*_`[\]]/g, "")}.**`, page.text].filter(Boolean).join(" ");
  return (
    <li className="grid gap-0.5">
      <ItemLink icon={iconOf("page")} name={page.title} href={inBase(path)} onOpen={() => onNavigate(path)} />
      {/* A piece of a page is Markdown, and may stop in the middle of a sentence. */}
      {text && <div className="line-clamp-4 text-soft-foreground"><MarkdownRenderer content={`${text}${page.cut ? "…" : ""}`} bare /></div>}
      <span className="text-muted-foreground">{by} changed it {sayWhen(new Date(page.changed_at))}</span>
    </li>
  );
}

/** Pages that may say it already, beside what would be changed: what a reviewer compares it with. */
export function RelatedPages({ insight, onNavigate }: { insight: InsightDetail; onNavigate: Navigate }) {
  const { data, isError, refetch } = useInsightPages(insight.id, true);
  const names = useNames(data?.items.map((p) => p.changed_by) ?? []);
  const nobody = <p className="text-muted-foreground">No Knowledge page covers this yet.{insight.status !== "declined" && " Consider creating one."}</p>;
  return (
    <Part title="Related Knowledge pages">
      {isError && <Later what="The pages could not be read." onAgain={() => void refetch()} />}
      {!data && !isError && <Loading label="Looking for pages"><LoadingRows rows={3} /></Loading>}
      {data && (data.items.length === 0 ? nobody : <Lines>{data.items.map((p) => <PageLine key={`${p.id} ${p.heading ?? ""}`} page={p} by={names[p.changed_by.toLowerCase()] ?? (p.changed_by || "The platform")} onNavigate={onNavigate} />)}</Lines>)}
    </Part>
  );
}

export function Suggested({ insight: { suggested } }: { insight: InsightDetail }) {
  if (suggested.length === 0) return null;
  return (
    <Part title="What could be changed">
      <p className="text-muted-foreground">Proposed together with the insight. Approving does not make these changes.</p>
      <Lines>
        {suggested.map((s, i) => (
          <li key={i} className="grid gap-0.5">
            <span>{saySuggested(s.action_type)}{s.target && <> of <span className="font-mono text-code wrap-anywhere">{s.target}</span></>}</span>
            {s.detail && <span className="whitespace-pre-line text-soft-foreground wrap-anywhere">{s.detail}</span>}
            {s.query_sql && <pre className="overflow-x-auto rounded-sm bg-muted px-2 py-1.5 font-mono text-code whitespace-pre-wrap wrap-anywhere">{s.query_sql}</pre>}
          </li>
        ))}
      </Lines>
    </Part>
  );
}
