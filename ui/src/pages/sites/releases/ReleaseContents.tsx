import { useState, type ReactNode } from "react";
import { ArrowRight } from "lucide-react";

import { useReleaseFiles, useReleaseRedirects, type ReleaseRow } from "@/api/sites/releases";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { formatBytes } from "@/lib/format";
import { sayCount } from "@/lib/values";
import { kindOf } from "../files/kinds";
import { PageLink, Quiet } from "../parts";
import type { Navigate } from "../words";
import { toFileIn } from "./Problems";

const SEARCH_FROM = 20;

interface Pages<T> {
  data?: { pages: { items: T[]; total: number; all: number }[] };
  isError: boolean;
  hasNextPage: boolean;
  isFetchingNextPage: boolean;
  fetchNextPage: () => unknown;
  refetch: () => unknown;
}

/** A long list that opens on request, and is read a page at a time. */
function Rows<T>({ read, what, find, q, onQ, none, row }: { read: Pages<T>; what: string; find: string; q: string; onQ: (q: string) => void; none: string; row: (item: T) => ReactNode }) {
  const pages = read.data?.pages;
  if (!pages) return read.isError ? <NotLoaded small what={what} onRetry={() => void read.refetch()} /> : <Loading><LoadingRows rows={3} /></Loading>;
  const items = pages.flatMap((p) => p.items);
  const { total, all } = pages[0]!;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-2">
      {all > SEARCH_FROM && <SearchInput className="w-full max-w-80" value={q} onChange={(e) => onQ(e.target.value)} placeholder={find} aria-label={find} />}
      {items.length > 0 ? <ul aria-label={what} className="w-full">{items.map(row)}</ul> : <p className="text-muted-foreground">{none.replace("%", q.trim())}</p>}
      {read.hasNextPage && <Button type="button" variant="link" className="-ml-1 px-1" busy={read.isFetchingNextPage && "Loading…"} onClick={() => void read.fetchNextPage()}>Show more. {sayCount(total - items.length)} are left</Button>}
    </div>
  );
}

const LINE = "flex min-w-0 items-center gap-2 border-b py-1.5 last:border-b-0";

export function ReleaseFiles({ site, release: r, onNavigate }: { site: string; release: ReleaseRow; onNavigate: Navigate }) {
  const [open, setOpen] = useState(r.files <= 8);
  return (
    <SectionCard title={<>Files <Quiet className="font-normal">{sayCount(r.files)}, {formatBytes(r.bytes)}</Quiet></>} action={r.files > 8 ? <Button type="button" variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide files" : "Show files"}</Button> : undefined}>
      {open && <FileRows site={site} number={r.number} onNavigate={onNavigate} />}
    </SectionCard>
  );
}

function FileRows({ site, number, onNavigate }: { site: string; number: number; onNavigate: Navigate }) {
  const [q, setQ] = useState("");
  const read = useReleaseFiles(site, number, { q, sort: "path" });
  return (
    <Rows read={read} what="The files" find="Find a file" q={q} onQ={setQ} none="No file has “%” in its name." row={(f) => {
      const { word, icon: Icon } = kindOf(f.path);
      return <li key={f.path} className={LINE}><Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" /><span className="min-w-0 flex-1"><PageLink to={toFileIn(site, number, f.path)} onNavigate={onNavigate}><span className="wrap-anywhere">{f.path}</span></PageLink></span><Quiet className="shrink-0">{word}</Quiet><Quiet className="w-18 shrink-0 text-right max-md:hidden">{formatBytes(f.size)}</Quiet></li>;
    }} />
  );
}

/** Nothing where a release has no redirects. */
export function ReleaseRedirects({ site, number }: { site: string; number: number }) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const read = useReleaseRedirects(site, number, q);
  const all = read.data?.pages[0]?.all ?? 0;
  if (all === 0) return null;
  return (
    <SectionCard title={<>Redirects <Quiet className="font-normal">{sayCount(all)}</Quiet></>} action={<Button type="button" variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide redirects" : "Show redirects"}</Button>}>
      {open && <Rows read={read} what="The redirects" find="Find an address" q={q} onQ={setQ} none="No redirect has “%” in its address." row={(x) => <li key={x.from} className={LINE}><span className="min-w-0 wrap-anywhere">{x.from}</span><ArrowRight aria-label="to" className="size-3.5 shrink-0 text-muted-foreground" /><span className="min-w-0 flex-1 wrap-anywhere">{x.to}</span></li>} />}
    </SectionCard>
  );
}
