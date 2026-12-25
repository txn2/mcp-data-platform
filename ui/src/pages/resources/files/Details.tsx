import type { ReactNode } from "react";
import { Download, FolderOpen, Pencil } from "lucide-react";

import type { FileRow } from "@/api/portal/hooks/resourceList";
import { useItemUses, useWhoCanOpen, type UseList } from "@/api/portal/hooks/whoCanOpen";
import { useResource } from "@/api/resources/hooks";
import { Person } from "@/components/patterns/Person";
import { placeOf } from "@/components/reading/UsedByCard";
import { Button } from "@/components/ui/button";
import { Fact, Facts, ItemLink, TagList, When } from "@/components/ui/values";
import { Sheet } from "@/components/ui/sheet";
import { inBase } from "@/lib/inApp";
import { formatBytes } from "@/lib/format";
import { plural } from "@/lib/values";
import type { Navigate } from "@/pages/assets/parts/AssetsFrame";
import { WhoHas } from "@/pages/assets/parts/who";
import { useAuthStore } from "@/stores/auth";
import { FileThumb } from "../parts/FileThumb";
import { siteState } from "../parts/siteTimesFormat";
import { SEARCH_CHOICES } from "./FileForms";
import { kindOfFile, placeOfFile, type FileItem, type FolderItem, type Kept } from "./items";
import { libraryName, sayPlace } from "./libraries";
import { parentOf } from "./place";

const SEARCH: Record<string, string> = Object.fromEntries(SEARCH_CHOICES.map((c) => [c.value, c.value === "none" ? "No. People open it from its folder" : c.label]));

function UsedBy({ used, onNavigate }: { used: UseList; onNavigate: Navigate }) {
  return (
    <span className="flex flex-wrap items-center gap-x-3 *:min-h-6">
      {used.data.slice(0, 3).map((u) => <ItemLink key={`${u.kind}:${u.id}`} name={u.name} href={inBase(placeOf(u))} onOpen={() => onNavigate(placeOf(u))} />)}
      {used.total > 3 && <span className="text-muted-foreground">and {used.total - 3} more</span>}
    </span>
  );
}

/** What is asked of the server about one file, each fact as it comes. */
function AskedFacts({ row, mine, onNavigate }: { row: FileRow; mine: boolean; onNavigate: Navigate }) {
  const { data: whole } = useResource(row.id);
  const who = useWhoCanOpen("resources", row.id).data;
  const used = useItemUses("resources", row.id).data?.used_by;
  return (
    <>
      {who && <Fact label="Who can open it"><WhoHas who={who} mine={mine} noun="file" /></Fact>}
      {whole && <Fact label="Included in search">{SEARCH[whole.index_policy ?? "full"]}</Fact>}
      {used && used.total > 0 && <Fact label="Used by"><UsedBy used={used} onNavigate={onNavigate} /></Fact>}
    </>
  );
}

const onSites = (row: FileRow) => siteState({ visible_from: row.visible_from ?? undefined, visible_until: row.visible_until ?? undefined })?.label ?? "Always shown";

function FileFacts({ item: { row }, mine, onTag, onNavigate }: { item: FileItem; mine: boolean; onTag: (tag: string) => void; onNavigate: Navigate }) {
  return (
    <>
      <FileThumb file={row} className="aspect-auto h-44 rounded-md" />
      <Facts>
        <Fact label="Where">{placeOfFile(row) || "Shared with you"}</Fact>
        <Fact label="Kind">{kindOfFile(row)}</Fact>
        <Fact label="Size">{formatBytes(row.size_bytes)}</Fact>
        <Fact label="Changed"><When at={row.updated_at} /></Fact>
        <Fact label="Uploaded by"><Person email={row.uploader_email} /></Fact>
        <Fact label="Version">{row.version}</Fact>
        <AskedFacts row={row} mine={mine} onNavigate={onNavigate} />
        {row.projects.length > 0 && <Fact label="In projects">{row.projects.map((p) => p.name).join(", ")}</Fact>}
        {row.on_site && <Fact label="On sites">{onSites(row)}</Fact>}
        <Fact label="Last read">{row.last_read_at ? <When at={row.last_read_at} /> : "Not yet"}</Fact>
      </Facts>
      {row.description && <Part title="Description"><p className="wrap-anywhere whitespace-pre-line">{row.description}</p></Part>}
      {row.tags.length > 0 && <Part title="Tags"><TagList tags={row.tags} onOpen={onTag} limit={20} /></Part>}
    </>
  );
}

const Part = ({ title, children }: { title: string; children: ReactNode }) => <section className="grid gap-1"><h3 className="font-semibold">{title}</h3>{children}</section>;

function FolderFacts({ item: { row } }: { item: FolderItem }) {
  return (
    <>
      <Facts>
        <Fact label="Where">{sayPlace(row.library, parentOf(row.path), row.library_name)}</Fact>
        <Fact label="Kind">Folder</Fact>
        <Fact label="Size">{plural(row.files, "file")}, {formatBytes(row.size_bytes)}</Fact>
        {row.newest_at && <Fact label="Changed"><When at={row.newest_at} /></Fact>}
        <Fact label="Library">{libraryName(row.library, row.library_name)}</Fact>
      </Facts>
      {row.description && <Part title="Description"><p className="wrap-anywhere whitespace-pre-line">{row.description}</p></Part>}
    </>
  );
}

const isOwn = ({ row }: FileItem, me = "") => row.uploader_email.toLowerCase() === me.toLowerCase();

/** What there is to know of a file or a folder, beside the list. */
export function Details({ item, onClose, onOpen, onChange, onDownload, onTag, onNavigate }: {
  item: Kept;
  onClose: () => void;
  onOpen: () => void;
  /** Left out where the reader may not change it. */
  onChange?: () => void;
  onDownload: () => void;
  onTag: (tag: string) => void;
  onNavigate: Navigate;
}) {
  const me = useAuthStore((s) => s.user?.email);
  return (
    <Sheet
      open
      kind="side"
      startAt="title"
      onClose={onClose}
      title={item.name}
      footer={
        <>
          {onChange && <Button type="button" variant="outline" onClick={onChange}><Pencil />Change…</Button>}
          <span className="flex-1" />
          <Button type="button" variant="outline" onClick={onDownload}><Download />Download</Button>
          <Button type="button" onClick={onOpen}><FolderOpen />Open</Button>
        </>
      }
    >
      {item.kind === "file" ? <FileFacts item={item} mine={isOwn(item, me)} onTag={onTag} onNavigate={onNavigate} /> : <FolderFacts item={item} />}
    </Sheet>
  );
}
