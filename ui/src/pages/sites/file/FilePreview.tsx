import { useState } from "react";

import { useFilePreview, useFileUses, type FilePreview as Preview } from "@/api/sites/files";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, Note, NotLoaded } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useDebounced } from "@/lib/useDebounced";
import { plural } from "@/lib/values";
import { isPageFile } from "../files/kinds";
import { quoted, wordsOf } from "../words";

const AFTER_TYPING_MS = 600;

/**
 * The page with the text as it is now. It was written by others, so it is drawn
 * in a frame that may do nothing: no scripts, no forms, no way out.
 */
export function FilePreview({ site, path, text, dirty, onLine }: { site: string; path: string; text: string; dirty: boolean; onLine: (line: number) => void }) {
  const own = isPageFile(path);
  const [page, setPage] = useState("");
  const settled = useDebounced(text, AFTER_TYPING_MS);
  const typing = settled !== text;
  const read = useFilePreview(site, path, settled, page, true);
  const uses = useFileUses(site, path, !own).data;
  const asDrawn = dirty ? "Including your unsaved changes" : "Saved version";
  return (
    <aside aria-label="Preview" className="flex min-h-0 min-w-0 flex-1 flex-col">
      <div className="flex min-h-control flex-none items-center gap-2 border-b px-3 py-1">
        {own ? <b className="font-semibold">Preview</b> : <PagePicker pages={uses?.pages ?? []} shown={page || read.data?.page?.path} onPage={setPage} />}
        <span role="status" className="ml-auto text-right text-muted-foreground">{read.isFetching || typing ? "Loading…" : asDrawn}</span>
      </div>
      <Shown read={read} onLine={onLine} />
    </aside>
  );
}

function Shown({ read, onLine }: { read: ReturnType<typeof useFilePreview>; onLine: (line: number) => void }) {
  if (read.isError) return <div className="p-3.5"><NotLoaded small what="The preview" onRetry={() => void read.refetch()} /><p className="mt-1 text-muted-foreground">{wordsOf(read.error)}</p></div>;
  return read.data ? <Drawn preview={read.data} onLine={onLine} /> : <div className="p-3.5"><Loading label="Loading the preview"><LoadingRows rows={5} /></Loading></div>;
}

/** A template or a style is drawn in one of the pages that use it. */
function PagePicker({ pages, shown, onPage }: { pages: { path: string }[]; shown?: string; onPage: (path: string) => void }) {
  if (pages.length < 2) return <b className="min-w-0 truncate font-semibold">Preview{shown && ` of ${shown}`}</b>;
  return (
    <Select value={shown} onValueChange={onPage}>
      <SelectTrigger aria-label="Page in the preview" className="w-auto max-w-full min-w-0"><SelectValue>Preview of {shown}</SelectValue></SelectTrigger>
      <SelectContent>{pages.map((p) => <SelectItem key={p.path} value={p.path}>{p.path}</SelectItem>)}</SelectContent>
    </Select>
  );
}

function Drawn({ preview: p, onLine }: { preview: Preview; onLine: (line: number) => void }) {
  if (p.failures?.length) return <div className="p-3.5"><Failures failures={p.failures} onLine={onLine} /></div>;
  if (p.deleted) return <div className="p-3.5"><Note tone="warn" title={`This change removes the page${p.page ? ` ${quoted(p.page.path)}` : ""}.`} /></div>;
  if (!p.page) return <p className="p-3.5 text-muted-foreground">No page uses this file.</p>;
  return (
    <>
      {!!p.left_out && <p className="flex-none border-b px-3 py-1.5 text-muted-foreground">{plural(p.left_out, "file")} of this page {p.left_out === 1 ? "is" : "are"} not included in the preview. A preview can include files of up to 1 MB each and 8 MB in total.</p>}
      {p.scripts && <p className="flex-none border-b px-3 py-1.5 text-muted-foreground">Scripts do not run in the preview. Open the page in dev to see the full page.</p>}
      <iframe title={`Preview of ${p.page.path}`} sandbox="" srcDoc={p.html ?? ""} className="min-h-80 w-full flex-1 bg-white" />
    </>
  );
}

/** Why a page cannot be made. The line is in this file only when the file is named so. */
export function Failures({ failures, path, onLine }: { failures: NonNullable<Preview["failures"]>; path?: string; onLine: (line: number) => void }) {
  const first = failures[0]!;
  const here = first.line !== undefined && (path === undefined || first.file === undefined || first.file === path);
  return (
    <Note tone="error" title={`${first.file ?? "The page"} cannot be created with this change.`}>
      <p className="wrap-anywhere">{first.line && `Line ${first.line}: `}{first.message}</p>
      {failures.length > 1 && <p>There are {failures.length - 1} more problems. Correct this one first.</p>}
      {here && <Button type="button" variant="outline" className="mt-2" onClick={() => onLine(first.line!)}>Go to line {first.line}</Button>}
    </Note>
  );
}
