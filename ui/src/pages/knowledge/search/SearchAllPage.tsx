import { useEffect, useRef } from "react";

import { LONGEST, MOST_FOUND } from "@/api/portal/hooks/knowledgeSearch";
import { AttributeChips, FilterRefused } from "@/components/attributes/AttributeChips";
import { AttributeFilter } from "@/components/attributes/AttributeFilter";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Loading, LoadingRows } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import { plural, sayCount } from "@/lib/values";
import { KnowledgeFrame, type KnowledgePageProps, type Navigate } from "../parts/KnowledgeFrame";
import { Before } from "./Before";
import { KIND } from "./kinds";
import { Kinds, KindsButton } from "./KindChoice";
import { Down, Hidden, NothingFound, NotSearched } from "./Missing";
import { Results } from "./Results";
import { useAsked, type Search } from "./useAsked";

const BY = [{ value: "best" as const, label: "Best first", text: "Best first" }, { value: "kind" as const, label: "By kind", text: "By kind" }];

const NAMED = 3;

function sayFound({ answer, busy }: Search): string {
  if (busy) return "Searching…";
  const n = answer?.items.length ?? 0;
  if (n === 0) return "";
  const what = n >= MOST_FOUND ? `The ${MOST_FOUND} best` : plural(n, "result");
  return answer?.words_only ? `${what}. Only the words were compared, so a result that says it in other words can be missing.` : what;
}

function sayWhere(kinds: Search["asked"]["kinds"]): string {
  const names = kinds.map((k) => KIND[k].many);
  if (names.length === 0) return "everything you may open";
  return `only in ${names.length > NAMED ? `${names.slice(0, NAMED).join(", ")} and ${sayCount(names.length - NAMED)} more` : names.join(", ")}`;
}

function sayWhat(search: Search): string {
  const typed = [...search.box.typed.trim()].length;
  if (typed === 1) return "Type one more letter to start searching.";
  if (typed >= LONGEST) return `A search can have up to ${LONGEST} characters.`;
  return search.searches ? sayFound(search) : `Searches ${sayWhere(search.asked.kinds)}. Results include similar words: “refund” also finds “returns”.`;
}

const asks = ({ asked: { kinds } }: Search, phone: boolean) => {
  if (kinds.length === 0) return phone ? "Search Knowledge" : "Search everything that is known";
  return `Search in ${kinds.length === 1 ? KIND[kinds[0]!].many : plural(kinds.length, "kind")}`;
};

function Box({ search }: { search: Search }) {
  const phone = useIsMobile();
  const field = useRef<HTMLInputElement>(null);
  const { asked, box, change } = search;
  // On a phone the keyboard would cover what there is to search.
  useEffect(() => {
    if (!phone) field.current?.focus({ preventScroll: true });
  }, [phone]);
  return (
    <div className="flex flex-wrap items-center gap-2">
      <SearchInput ref={field} type="search" maxLength={LONGEST} aria-label="Search everything that is known" aria-describedby="knowledge-search-says" placeholder={asks(search, phone)} value={box.typed} onChange={(e) => box.type(e.target.value)} onKeyDown={(e) => e.key === "Enter" && box.now()} className="min-w-55 flex-1 max-md:basis-full" />
      <AttributeFilter terms={asked.terms} onChange={(terms) => change({ terms })} />
      <KindsButton search={search} className="lg:hidden" />
    </div>
  );
}

function Answer({ search, onNavigate }: { search: Search; onNavigate: Navigate }) {
  const { answer, failed, error, busy, searches, asked } = search;
  if (!searches) return <Before search={search} onNavigate={onNavigate} />;
  if (failed) return (error as { status?: number } | null)?.status === 400 && asked.terms.length > 0 ? <FilterRefused error={error!} nouns="results" /> : <Down search={search} />;
  if (!answer) return <div className="rounded-md border bg-card px-4"><Loading label="Searching"><LoadingRows rows={7} /></Loading></div>;
  const nothing = answer.items.length === 0;
  return (
    <div aria-busy={busy || undefined} className="grid grid-cols-[minmax(0,1fr)] gap-3.5 aria-busy:opacity-60">
      {!nothing && <NotSearched answer={answer} search={search} />}
      {nothing ? <NothingFound answer={answer} search={search} onNavigate={onNavigate} /> : <Results search={search} items={answer.items} onNavigate={onNavigate} />}
      <Hidden answer={answer} search={search} onNavigate={onNavigate} />
    </div>
  );
}

/** Searches all of Knowledge, and what people make with it: one list, the best answer first (#3333). */
export function SearchAllPage(props: KnowledgePageProps) {
  const search = useAsked(props);
  const { asked, answer, change, searches } = search;
  const aside = searches || asked.kinds.length > 0;
  return (
    <KnowledgeFrame tab="search" onNavigate={props.onNavigate}>
      <div className={aside ? "grid grid-cols-[minmax(0,1fr)] items-start gap-4 lg:grid-cols-[minmax(0,1fr)_15rem]" : "grid grid-cols-[minmax(0,1fr)] gap-4"}>
        <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
          <Box search={search} />
          <AttributeChips terms={asked.terms} onChange={(terms) => change({ terms })} />
          <div className="flex min-h-control flex-wrap items-center justify-between gap-2">
            <p id="knowledge-search-says" role="status" className="min-w-0 flex-1 text-muted-foreground">{sayWhat(search)}</p>
            {searches && (answer?.items.length ?? 0) > 1 && <SegmentedControl label="Order" value={asked.by} onChange={(by) => change({ by })} options={BY} />}
          </div>
          <Answer search={search} onNavigate={props.onNavigate} />
        </div>
        {aside && <aside aria-label="Narrow the results" className="rounded-md border bg-card p-3.5 max-lg:hidden"><Kinds search={search} /></aside>}
      </div>
    </KnowledgeFrame>
  );
}
