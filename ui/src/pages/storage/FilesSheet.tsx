import { useState } from "react";

import { useStorageFiles, type FilesOf } from "@/api/admin/hooks/storage";
import type { StorageEntry, StorageFile } from "@/api/admin/types";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { When } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { useDebounced } from "@/lib/useDebounced";
import { sayCount } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { entryPage, sayPurpose } from "./stores";

const SEARCH_FROM = 8;

const KINDS: Record<StorageEntry["kind"], string> = { asset: "Asset", resource: "Resource", collection: "Collection", automation: "Automation", site: "Site", table: "Table", map: "Map" };
/** What of an entry is gone, when it is not the entry itself. */
function sayPart({ part, version }: StorageEntry): string {
  if (part === "picture") return "only its preview picture is missing";
  if (part === "copy") return "the copy that queries read is missing";
  return part === "version" ? `version ${version ?? ""} is missing`.replace("  ", " ") : "";
}

function Entry({ entry, go }: { entry: StorageEntry; go: (path: string) => void }) {
  const page = entry.in_trash ? "" : entryPage(entry.kind, entry.id);
  const part = sayPart(entry);
  return (
    <>
      {page ? <InnerLink to={page} go={go}>{entry.name}</InnerLink> : <span className="font-medium">{entry.name}</span>}
      <span className="text-muted-foreground">{KINDS[entry.kind]}, saved <When at={entry.saved_at} />{part && `, ${part}`}{entry.in_trash && ", in the trash"}</span>
    </>
  );
}

function Unused({ file }: { file: StorageFile }) {
  return (
    <>
      <code className="font-mono text-code">{file.key}</code>
      <span className="text-muted-foreground">{formatBytes(file.bytes ?? 0)}{file.saved_at && <>, saved <When at={file.saved_at} /></>}</span>
    </>
  );
}

function sayWhat(of: FilesOf["of"], deletes: string) {
  if (of === "missing") return "People see these entries, but opening one fails, because its file is gone. Upload the file again or delete the entry.";
  return `No asset, resource or site has these files. ${deletes ? `The platform deletes them at the next count, when they are older than ${deletes}.` : "Nobody loses anything when they are deleted."}`;
}

type List = ReturnType<typeof useStorageFiles>;

function Found({ list, title, searched, go }: { list: List; title: string; searched: boolean; go: (path: string) => void }) {
  const first = list.data?.pages[0];
  if (list.isError) return <NotLoaded small what="The list" onRetry={() => void list.refetch()} />;
  if (!first) return <LoadingRows rows={6} />;
  if (first.items.length === 0) return <p className="text-muted-foreground">{searched ? "Nothing matches." : "There are none any more."}</p>;
  return (
    <>
      <ul aria-label={title}>
        {list.data!.pages.flatMap((p) => p.items).map((f) => <li key={f.key} className="grid justify-items-start gap-0.5 border-b py-2 wrap-anywhere last:border-b-0">{f.entry ? <Entry entry={f.entry} go={go} /> : <Unused file={f} />}</li>)}
      </ul>
      {list.hasNextPage && <Button type="button" variant="outline" className="justify-self-start" busy={list.isFetchingNextPage && "Loading…"} onClick={() => void list.fetchNextPage()}>Show more</Button>}
      {first.counted > first.all && <p className="text-muted-foreground">Only the first {sayCount(first.all)} of {sayCount(first.counted)} can be listed.</p>}
    </>
  );
}

interface Props {
  files: FilesOf;
  title: string;
  /** How old they are when they are deleted, empty when they are kept. */
  deletes: string;
  onClose: () => void;
  go: (path: string) => void;
}

/** The files behind a number. */
export function FilesSheet({ files, title, deletes, onClose, go }: Props) {
  const [typed, setTyped] = useState("");
  const list = useStorageFiles(files, useDebounced(typed.trim(), 300));
  const many = (list.data?.pages[0]?.all ?? 0) > SEARCH_FROM;
  return (
    <Sheet open kind="side" onClose={onClose} title={title} about={`${sayPurpose(files.purpose)}, ${files.bucket}`} footer={<Button type="button" onClick={onClose}>Close</Button>}>
      <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
        <p>{sayWhat(files.of, deletes)}</p>
        {many && <SearchInput type="search" aria-label="Search this list" placeholder="Search this list" value={typed} onChange={(e) => setTyped(e.target.value)} />}
        <Found list={list} title={title} searched={typed !== ""} go={go} />
      </div>
    </Sheet>
  );
}
