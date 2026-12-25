import type { ReactNode } from "react";

import { useFileSearch } from "@/api/sites/files";
import type { Site } from "@/api/sites/site";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { Marked } from "@/components/patterns/Marked";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { PageLink } from "../parts";
import { quoted, toFile, type Navigate } from "../words";
import type { FileAsked } from "./FileDialogs";
import { FileRow, useFileActions } from "./FileRow";
import { kindOf } from "./kinds";

/** Names and lines of text that hold the words, in every folder. */
export function FileFound({ site, find, change, onAsk, onNavigate }: { site: Site; find: string; change: boolean; onAsk: (asked: FileAsked) => void; onNavigate: Navigate }) {
  const read = useFileSearch(site.name, find);
  const first = read.data?.pages[0];
  const actions = useFileActions(site, first?.release ?? 0, change, onAsk);
  if (!first) return read.isError ? <NotLoaded what="The search" onRetry={() => void read.refetch()} /> : <Loading label="Searching the files"><LoadingRows rows={5} /></Loading>;
  const lines = read.data!.pages.flatMap((p) => p.lines);
  return (
    <>
      <h3 role="status" className="font-semibold">{plural(first.names_total, "name")} and {plural(first.lines_total, "line")} of text found</h3>
      <DownloadStatus download={actions.download} />
      <ul aria-label="File names" className="rounded-md border bg-card empty:hidden">{first.names.map((f) => <FileRow key={f.path} site={site} file={f} release={first.release} find={find} change={change} actions={actions} onNavigate={onNavigate} />)}</ul>
      {first.names_total > first.names.length && <p className="text-muted-foreground">The first {sayCount(first.names.length)} names are shown. Type more of the name to find the others.</p>}
      {lines.length > 0 && <Lines site={site.name} lines={lines} find={find} onNavigate={onNavigate} more={read.hasNextPage && <Button type="button" variant="link" className="justify-self-start px-1" busy={read.isFetchingNextPage && "Searching…"} onClick={() => void read.fetchNextPage()}>Show more lines</Button>} />}
      <Limits find={find} none={first.names_total + first.lines_total === 0} skipped={first.skipped} />
    </>
  );
}

/** What was not searched, or that there is nothing. */
function Limits({ find, none, skipped }: { find: string; none: boolean; skipped: number }) {
  return (
    <>
      {find.length < 2 && <p className="text-muted-foreground">Type two letters or more to search the text in the files as well.</p>}
      {none && <p>No file has {quoted(find.slice(0, 100))} in its name or text.</p>}
      {skipped > 0 && <p className="text-muted-foreground">The text of {plural(skipped, "large file")} was not searched.</p>}
    </>
  );
}

function Lines({ site, lines, find, more, onNavigate }: { site: string; lines: { path: string; line: number; text: string }[]; find: string; more: ReactNode; onNavigate: Navigate }) {
  return (
    <section className="grid gap-2">
      <h4 className="font-semibold">Text in files</h4>
      <ul className="rounded-md border bg-card">
        {lines.map((l) => {
          const Icon = kindOf(l.path).icon;
          return (
            <li key={`${l.path}:${l.line}`} className="flex items-start gap-2.5 border-b px-3 py-2 last:border-b-0">
              <Icon aria-hidden className="mt-0.5 size-4.5 shrink-0 text-muted-foreground" />
              <span className="min-w-0"><PageLink to={`${toFile(site, l.path)}?line=${l.line}`} onNavigate={onNavigate}><span className="wrap-anywhere">{l.path}</span></PageLink><span className="block text-muted-foreground wrap-anywhere"><span className="font-mono text-code"><Marked text={l.text} find={find} /></span>, line {sayCount(l.line)}</span></span>
            </li>
          );
        })}
      </ul>
      {more}
    </section>
  );
}
