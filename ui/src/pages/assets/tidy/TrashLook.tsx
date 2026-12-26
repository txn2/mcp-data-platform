import { RotateCcw } from "lucide-react";

import { trashContent, useTrashedCollection, type TrashRow } from "@/api/portal/hooks/trash";
import { BASE_URL, authHeaders } from "@/api/portal/client";
import { PreviewBody } from "@/components/AssetPreviewBody";
import { Person } from "@/components/patterns/Person";
import { DownloadButton } from "@/components/StandaloneDownload";
import { Button } from "@/components/ui/button";
import type { Neighbors } from "@/components/ui/list-sheet";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { When } from "@/components/ui/values";
import { ViewerIn } from "@/components/ui/viewer";
import { plural } from "@/lib/values";
import { Steps } from "../parts/Steps";
import { iconOf, kindOf, sayLeft } from "./trashWords";

function Held({ row }: { row: TrashRow }) {
  const read = useTrashedCollection(row.id);
  if (read.isPending) return <LoadingRows rows={4} />;
  if (!read.data) return <NotLoaded small what="The assets of this collection" onRetry={() => void read.refetch()} />;
  const { items, total, hidden } = read.data;
  const more = total - items.length - hidden;
  return (
    <div className="grid gap-2">
      <p>{total === 0 ? "This collection had no assets." : `This collection had ${plural(total, "asset")}. ${total === 1 ? "It was" : "They were"} not deleted.`}</p>
      <ul>
        {items.map((a) => {
          const Icon = iconOf({ kind: "asset", content_type: a.content_type });
          return <li key={a.id} className="flex items-center gap-2 border-t py-2"><Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" /><span className="min-w-0 wrap-anywhere">{a.name}</span></li>;
        })}
      </ul>
      {more > 0 && <p className="text-muted-foreground">And {plural(more, "more", "more")}</p>}
      {hidden > 0 && <p className="text-muted-foreground">{plural(hidden, "asset")} you do not have access to</p>}
    </div>
  );
}

function What({ row, onAgain }: { row: TrashRow; onAgain: () => void }) {
  if (row.kind === "collection") return <div className="overflow-auto p-4"><Held row={row} /></div>;
  if (row.kind === "view") return <p className="p-4">A saved view. The assets it shows were not deleted.</p>;
  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-auto">
      <ViewerIn fill download="place">
        <PreviewBody
          assetId={row.id}
          assetName={row.place?.filename ?? row.name}
          contentType={row.content_type ?? ""}
          sizeBytes={row.size_bytes}
          path={trashContent(row)}
          whenGone={<div className="p-4"><NotLoaded what="This item" still="It may have been restored or permanently deleted." onRetry={onAgain} /></div>}
        />
      </ViewerIn>
    </div>
  );
}

/** What a deleted thing holds, before it is brought back. */
export function TrashLook({ row, steps, busy, onRestore, onClose, onAgain }: { row: TrashRow; steps?: Neighbors; busy: boolean; onRestore: () => void; onClose: () => void; onAgain: () => void }) {
  const held = row.kind === "asset" || row.kind === "resource";
  return (
    <Sheet
      open
      wide
      fills
      startAt="title"
      dirty={false}
      className="md:max-w-5xl"
      onClose={onClose}
      title={row.name}
      about={(
        <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
          <span>{kindOf(row)}</span>
          <span>Deleted <When at={row.deleted_at} />{row.deleted_by ? <> by <Person email={row.deleted_by} /></> : ". It is unknown who deleted it."}</span>
          <span>{sayLeft(row.days_left)} left</span>
        </span>
      )}
      footer={(
        <>
          {steps && <Steps steps={steps} />}
          <span className="flex-1" />
          {held && <DownloadButton contentUrl={BASE_URL + trashContent(row)} name={row.name} contentType={row.content_type ?? ""} variant="outline" icon authHeaders={authHeaders} />}
          <Button type="button" busy={busy && "Restoring…"} reason={row.may_restore ? undefined : "Only its owner or an administrator can restore it."} onClick={onRestore}><RotateCcw aria-hidden />Restore</Button>
        </>
      )}
    >
      <What key={row.id} row={row} onAgain={onAgain} />
    </Sheet>
  );
}
