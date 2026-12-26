import { useEffect, useRef } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import { Search } from "lucide-react";

import type { FileSort, FolderView } from "@/api/sites/files";
import type { Site } from "@/api/sites/site";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { Pager } from "@/components/patterns/Pager";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { plural } from "@/lib/values";
import { PageLink } from "../parts";
import type { Navigate } from "../words";
import type { FileAsked } from "./FileDialogs";
import type { FilePlace } from "./FilesPage";
import { FileRow, FolderRow, useFileActions } from "./FileRow";
import { FOLDER_DOES } from "./kinds";

const SORT_WORDS: Record<FileSort, string> = { name: "Name", "-changed": "Last changed", "-size": "Size, largest first", kind: "Kind" };

interface FolderListProps {
  site: Site;
  place: FilePlace;
  read: UseQueryResult<FolderView>;
  change: boolean;
  onAsk: (asked: FileAsked) => void;
  onNavigate: Navigate;
}

export function FolderList(props: FolderListProps) {
  const { read, place } = props;
  if (read.data) return <Shown {...props} view={read.data} />;
  if (read.isError) return <NotLoaded what="The files" onRetry={() => void read.refetch()} />;
  return <div className="rounded-md border bg-card p-3.5"><Loading label={place.folder ? `Loading the folder ${place.folder}` : "Loading the files"}><LoadingRows rows={8} /></Loading></div>;
}

function Shown({ site, place, view, change, onAsk, onNavigate }: FolderListProps & { view: FolderView }) {
  const actions = useFileActions(site, view.release, change, onAsk);
  // Folders stand before the files, so they are on the first page only.
  const folders = place.page === 1 ? view.folders : [];
  const count = [view.folders.length > 0 && plural(view.folders.length, "folder"), view.total > 0 && plural(view.total, "file")].filter(Boolean).join(" and ");
  if (view.folders.length + view.total === 0) return <><Crumbs site={site} place={place} /><Say icon={Search} title="This folder has no files" actions={<Button type="button" variant="outline" onClick={() => place.set({ folder: "" })}>Go to the top folder</Button>}>Its files were deleted or moved, or the link is incomplete.</Say></>;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <Crumbs site={site} place={place} />
        {view.total > 1 && (
          <Select value={place.sort} onValueChange={(sort) => place.set({ sort: sort as FileSort })}>
            <SelectTrigger aria-label="Sort" className="ml-auto w-auto"><SelectValue>Sort: {SORT_WORDS[place.sort].toLowerCase()}</SelectValue></SelectTrigger>
            <SelectContent>{(Object.keys(SORT_WORDS) as FileSort[]).map((s) => <SelectItem key={s} value={s}>{SORT_WORDS[s]}</SelectItem>)}</SelectContent>
          </Select>
        )}
      </div>
      <DownloadStatus download={actions.download} />
      <ul aria-label={place.folder ? `Files in ${place.folder}` : "Files"} className="rounded-md border bg-card">
        {folders.map((f) => <FolderRow key={f.path} folder={f} does={FOLDER_DOES[f.path] ?? ""} change={change} to={place.address({ folder: f.path })} onOpen={() => place.set({ folder: f.path }, false)} onAsk={onAsk} />)}
        {view.items.map((f) => <FileRow key={f.path} site={site} file={f} release={view.release} change={change} actions={actions} onNavigate={onNavigate} />)}
      </ul>
      {view.total > view.per_page ? <Pager label="Pages of files" page={place.page} perPage={view.per_page} total={view.total} onPage={(page) => place.set({ page })} /> : <p className="text-muted-foreground">{count}</p>}
    </>
  );
}

/** Where the open folder is. The way up is a link, and the cursor lands on the folder that opened. */
function Crumbs({ site, place }: { site: Site; place: FilePlace }) {
  const here = useRef<HTMLElement>(null);
  const before = useRef(place.folder);
  useEffect(() => {
    if (before.current !== place.folder) here.current?.focus();
    before.current = place.folder;
  }, [place.folder]);
  const parts = place.folder.split("/").filter(Boolean);
  const all = [{ name: site.name, folder: "" }, ...parts.map((name, i) => ({ name, folder: `${parts.slice(0, i + 1).join("/")}/` }))];
  const shown = all.length > 4 ? [all[0]!, null, ...all.slice(-2)] : all;
  return (
    <nav aria-label="Folder" className="min-w-0">
      <ol className="flex flex-wrap items-center gap-x-1.5">
        {shown.map((c, i) => (
          <li key={c?.folder ?? "…"} className="flex min-w-0 items-center gap-x-1.5">
            {i > 0 && <span aria-hidden className="text-muted-foreground">/</span>}
            {c === null ? <span className="text-muted-foreground">…</span> : i === shown.length - 1 ? <b ref={here} tabIndex={-1} aria-current="page" className="font-semibold outline-none wrap-anywhere">{c.name}</b> : <PageLink to={place.address({ folder: c.folder })} onNavigate={() => place.set({ folder: c.folder }, false)}><span className="wrap-anywhere">{c.name}</span></PageLink>}
          </li>
        ))}
      </ol>
    </nav>
  );
}
