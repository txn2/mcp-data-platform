import { BookOpen, Clock, Plus } from "lucide-react";

import { FOUND_KINDS } from "@/api/portal/hooks/knowledgeSearch";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { sayCount } from "@/lib/values";
import { useSearched } from "@/pages/search/lately";
import { useAuthStore } from "@/stores/auth";
import type { Navigate } from "../parts/KnowledgeFrame";
import { NEW_PAGE } from "../pages/address";
import { KIND } from "./kinds";
import type { Search } from "./useAsked";

const CARD = "grid grid-cols-[minmax(0,1fr)] gap-2.5 rounded-md border bg-card p-4";

function Lately({ change }: Pick<Search, "change">) {
  const who = useAuthStore((s) => s.user?.email ?? "");
  const { words, forget } = useSearched(who);
  if (words.length === 0) return null;
  return (
    <section aria-label="Searched lately" className={CARD}>
      <div className="flex items-center justify-between gap-2">
        <h2 className="font-semibold">Searched lately</h2>
        <Button type="button" variant="link" className="px-0" onClick={forget}>Forget these</Button>
      </div>
      <div className="flex flex-wrap gap-2">
        {words.map((w) => <Button key={w} type="button" variant="outline" className="max-w-full" onClick={() => change({ words: w })}><Clock aria-hidden /><bdi className="truncate">{w}</bdi></Button>)}
      </div>
    </section>
  );
}

/** Before anything is typed: what was searched lately, and what there is to search. */
export function Before({ search, onNavigate }: { search: Search; onNavigate: Navigate }) {
  const writes = usePortalAccess().knowledge === "write";
  const { held, change } = search;
  if (held.isPending) return <div className={CARD}><Loading /></div>;
  if (held.isError) return <div className={CARD}><NotLoaded small what="What can be searched" still="The search itself still works." onRetry={() => void held.refetch()} /></div>;
  const kinds = FOUND_KINDS.flatMap((k) => held.data.find((h) => h.kind === k && h.count !== 0) ?? []);
  if (kinds.every((k) => k.count === undefined)) {
    return (
      <Say icon={BookOpen} title="Nothing is written down yet" actions={writes && <Button type="button" onClick={() => onNavigate(NEW_PAGE)}><Plus aria-hidden />Write the first page</Button>}>
        What people write, and what the catalog holds, can be found here.
      </Say>
    );
  }
  return (
    <>
      <Lately change={change} />
      <section aria-label="Included in search" className={CARD}>
        <h2 className="font-semibold">Included in search</h2>
        <ul className="grid gap-x-8 md:grid-cols-2">
          {kinds.map(({ kind, count }) => {
            const { icon: Icon, many, about } = KIND[kind];
            return (
              <li key={kind} className="flex items-start gap-2.5 border-t py-2">
                <Icon aria-hidden className="mt-0.5 size-4.5 shrink-0 text-muted-foreground" />
                <div className="grid min-w-0 flex-1 justify-items-start">
                  <Button type="button" variant="link" className="h-auto px-0 max-md:min-h-11" aria-label={`Search only in ${many}`} onClick={() => change({ kinds: [kind] })}>{many}</Button>
                  <span className="text-muted-foreground">{about}</span>
                </div>
                {count !== undefined && <span className="text-muted-foreground tabular-nums">{sayCount(count)}</span>}
              </li>
            );
          })}
        </ul>
      </section>
    </>
  );
}
