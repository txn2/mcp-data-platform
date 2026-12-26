import { useState, type ReactNode } from "react";
import { Pencil, Plus, Trash2 } from "lucide-react";

import { useReleaseChanges, type ChangedFile, type FileChange } from "@/api/sites/releases";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, Note } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { plural, sayCount } from "@/lib/values";

const SIGNS = { changed: Pencil, added: Plus, deleted: Trash2 };
const WORDS = { changed: "Changed", added: "New", deleted: "Removed" };
const ORDER: FileChange[] = ["changed", "added", "deleted"];
const FEW = 8;
const MORE = 50;
const ALL = "all";

/**
 * The files that differ between two releases, a few at first. The names are
 * those of files somebody published, so they are only ever text.
 */
export function ChangedFiles({ site, to, from, none, failed, words = WORDS, link }: ChangedProps) {
  const [q, setQ] = useState("");
  const [change, setChange] = useState<FileChange | "">("");
  const [most, setMost] = useState(FEW);
  const read = useReleaseChanges(site, to, from, { q, change });
  const pages = read.data?.pages ?? [];
  const [first] = pages;
  if (!first) return <Unread error={read.error} still={failed} busy={read.isFetching} onRetry={() => void read.refetch()} />;
  if (first.all === 0) return <p>{none}</p>;
  const files = pages.flatMap((p) => p.items);
  const showMore = () => {
    setMost(most + MORE);
    if (files.length < most + MORE && read.hasNextPage) void read.fetchNextPage();
  };
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <h3 className="font-semibold">{plural(first.all, "file")} {first.all === 1 ? "is" : "are"} different</h3>
      {first.all > FEW && (
        <div className="flex flex-wrap items-center gap-2">
          <Which first={first} change={change} words={words} onChange={(next) => { setChange(next); setMost(FEW); }} />
          <SearchInput value={q} onChange={(e) => { setQ(e.target.value); setMost(FEW); }} placeholder="Find a file" aria-label="Find a file" className="min-w-40 flex-1" />
        </div>
      )}
      <ul aria-label="Files that are different">
        {files.slice(0, most).map((f) => <Row key={f.path} change={f.change} word={words[f.change]}>{link?.(f) ?? f.path}</Row>)}
        {files.length === 0 && <li className="py-1.5 text-muted-foreground">No file matches “{q.trim()}”.</li>}
      </ul>
      {files.length > 0 && <ShowMore left={first.total - Math.min(most, files.length)} busy={read.isFetchingNextPage} onMore={showMore} />}
    </section>
  );
}

function Unread({ error, still, busy, onRetry }: { error: Error | null; still?: string; busy: boolean; onRetry: () => void }) {
  if (!error) return <Loading label="Comparing the releases"><LoadingRows rows={3} /></Loading>;
  return <Note tone="error" title="The releases could not be compared.">{error.message} {still} <Button type="button" variant="link" className="px-1" busy={busy && "Comparing…"} onClick={onRetry}>Compare again</Button></Note>;
}

interface ChangedProps {
  site: string;
  to: number;
  /** Left out: the release before it. */
  from?: number;
  /** What it says when no file differs. */
  none: ReactNode;
  /** What can still be done when the two cannot be compared. */
  failed?: string;
  words?: Record<FileChange, string>;
  /** Opens one of them. */
  link?: (file: ChangedFile) => ReactNode;
}

function Which({ first, change, words, onChange }: { first: { all: number; filters: { change?: { value: string; count: number }[] } }; change: FileChange | ""; words: Record<FileChange, string>; onChange: (change: FileChange | "") => void }) {
  const counts = new Map((first.filters.change ?? []).map((c) => [c.value, c.count]));
  const said = (k: FileChange) => (counts.has(k) ? `${words[k]}, ${sayCount(counts.get(k)!)}` : words[k]);
  return (
    <Select value={change || ALL} onValueChange={(v) => onChange(v === ALL ? "" : (v as FileChange))}>
      <SelectTrigger aria-label="Which files"><SelectValue /></SelectTrigger>
      <SelectContent>
        <SelectItem value={ALL}>All, {sayCount(first.all)}</SelectItem>
        {ORDER.filter((k) => k === change || counts.get(k)).map((k) => <SelectItem key={k} value={k}>{said(k)}</SelectItem>)}
      </SelectContent>
    </Select>
  );
}

function Row({ change, word, children }: { change: FileChange; word: string; children: ReactNode }) {
  const Sign = SIGNS[change];
  return <li className="flex min-w-0 items-center gap-2 border-b py-1.5 last:border-b-0"><Sign aria-hidden className="size-3.75 shrink-0 text-muted-foreground" /><span className="min-w-0 flex-1 wrap-anywhere">{children}</span><span className="shrink-0 text-muted-foreground">{word}</span></li>;
}

function ShowMore({ left, busy, onMore }: { left: number; busy: boolean; onMore: () => void }) {
  if (left <= 0) return null;
  return <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" busy={busy && "Loading…"} onClick={onMore}>Show {sayCount(Math.min(MORE, left))} more{left > MORE && `. ${sayCount(left - MORE)} are left`}</Button>;
}
