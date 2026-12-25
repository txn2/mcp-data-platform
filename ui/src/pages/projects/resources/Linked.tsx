import { Download, ExternalLink, FileText, Folder, FolderOpen, Link, Lock, X } from "lucide-react";

import type { ProjectHeader } from "@/api/portal/hooks/projectHeader";
import { useLinkedHere, type ItemKind, type ListedItem } from "@/api/portal/hooks/projectItems";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { useDownload, type Download as Job } from "@/components/download/useDownload";
import { Marked } from "@/components/patterns/Marked";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { formatBytes } from "@/lib/format";
import { inApp, inBase } from "@/lib/inApp";
import { downloadFile } from "@/pages/resources/files/downloads";
import { useAuthStore } from "@/stores/auth";
import { LinkTo, PartCard, PersonName } from "../parts";
import { actions, type May, type Navigate } from "../words";
import { keptAt } from "./keptAt";

const KINDS: ItemKind[] = ["resource", "resource_folder"];

interface LinkedProps {
  project: ProjectHeader;
  may: May;
  /** What is looked for in the files above, looked for here too. */
  find: string;
  hidden: number;
  onLink: () => void;
  onTakeOut: (item: ListedItem) => void;
  onNavigate: Navigate;
}

const allOf = ({ data }: ReturnType<typeof useLinkedHere>) => ({ items: data?.pages.flatMap((p) => p.items) ?? [], total: data?.pages[0]?.total });

/** Files and folders of other libraries. Each stays where it is, with its own access. */
export function Linked({ project, may, find, hidden, onLink, onTakeOut, onNavigate }: LinkedProps) {
  const list = useLinkedHere(project.id, KINDS, find);
  const download = useDownload();
  const { items, total } = allOf(list);
  if (find && total === 0) return null;
  return (
    <PartCard title="Linked from elsewhere" count={total || undefined} side={may.write && <Button type="button" variant="outline" data-focus="link" onClick={onLink}><Link aria-hidden />Link a file or folder</Button>}>
      {list.data && <p className="-mt-1.5 text-muted-foreground">{whatItIs(items.length > 0, may.write)}</p>}
      <NotYet list={list} />
      <ul className="empty:hidden">{items.map((i) => <Row key={`${i.kind}:${i.id}`} item={i} find={find} download={download} onTakeOut={onTakeOut} onNavigate={onNavigate} />)}</ul>
      <MoreOf list={list} />
      {!find && <Hidden n={hidden} />}
      <DownloadStatus download={download} />
    </PartCard>
  );
}

function NotYet({ list }: { list: ReturnType<typeof useLinkedHere> }) {
  if (list.isLoadingError) return <NotLoaded small what="What is linked" still="The files above are not touched by this." onRetry={() => void list.refetch()} />;
  return list.isPending && <LoadingRows rows={3} />;
}

const MoreOf = ({ list }: { list: ReturnType<typeof useLinkedHere> }) => list.hasNextPage && <Button type="button" variant="link" className="-ml-1 w-fit px-1" busy={list.isFetchingNextPage && "Loading…"} onClick={() => void list.fetchNextPage()}>Show more</Button>;

function whatItIs(some: boolean, write: boolean): string {
  if (some) return "Linked files stay in their own library, which controls who can open them.";
  return write ? "You can link a file or folder of another library here. It is not copied." : "Nothing is linked.";
}

const Hidden = ({ n }: { n: number }) => n > 0 && <p className="flex items-center gap-1.5 text-xs text-muted-foreground"><Lock aria-hidden className="size-3.5 shrink-0" />{n === 1 ? "1 more is linked that you cannot open. Its name is not shown to you." : `${n} more are linked that you cannot open. Their names are not shown to you.`}</p>;

const text = (v: unknown) => (typeof v === "string" ? v : "");

const Changed = ({ at, by }: { at: string; by: string }) => at && <><When at={at} />{by && <>, <PersonName email={by} /></>}</>;

function Row({ item: i, find, download, onTakeOut, onNavigate }: { item: ListedItem; find: string; download: Job } & Pick<LinkedProps, "onTakeOut" | "onNavigate">) {
  const Icon = i.kind === "resource" ? FileText : Folder;
  const size = i.facts.size_bytes ? formatBytes(Number(i.facts.size_bytes)) : "";
  const user = useAuthStore((s) => s.user);
  const kept = keptAt(i, user);
  const name = i.name || "No name";
  const changed = <Changed at={text(i.facts.updated_at)} by={text(i.facts.changed_by)} />;
  return (
    <li className="flex min-w-0 items-center gap-2.5 border-t py-1 first:border-t-0">
      <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
      <div className="min-w-0 flex-1 py-0.5">
        <LinkTo to={i.path ? inApp(i.path) : kept.path} data-focus={`linked-${i.kind}:${i.id}`} onNavigate={onNavigate} className="font-medium"><span className="line-clamp-3 wrap-anywhere">{i.kind === "resource_folder" && <span className="sr-only">Folder </span>}<Marked text={name} find={find} /></span></LinkTo>
        <p className="text-xs wrap-anywhere text-muted-foreground">{kept.says}</p>
        <p className="text-xs text-muted-foreground md:hidden">{size && `${size} · `}{changed}</p>
      </div>
      <span className="w-52 shrink-0 text-xs text-muted-foreground max-md:hidden">{changed}</span>
      <span className="w-18 shrink-0 text-right text-xs text-muted-foreground tabular-nums max-md:hidden">{size}</span>
      <RowMenu item={i} name={name} kept={kept.path} download={download} out={i.can_take_out ? () => onTakeOut(i) : undefined} onNavigate={onNavigate} />
    </li>
  );
}

function RowMenu({ item: i, name, kept, download, out, onNavigate }: { item: ListedItem; name: string; kept: string; download: Job; out?: () => void; onNavigate: Navigate }) {
  const path = i.path ? inApp(i.path) : kept;
  return (
    <ActionMenu
      label={`More for ${name.slice(0, 80)}`}
      groups={[
        actions(
          { id: "tab", label: "Open in a new tab", icon: ExternalLink, onSelect: () => void window.open(inBase(path), "_blank", "noopener") },
          i.kind === "resource" && { id: "where", label: "Show where it is kept", icon: FolderOpen, onSelect: () => onNavigate(kept) },
          i.kind === "resource" && { id: "down", label: "Download", icon: Download, onSelect: () => void download.run(name, downloadFile({ id: i.id, filename: name })) },
          { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(window.location.origin + inBase(path)) },
        ),
        actions(Boolean(out) && { id: "out", label: "Take it out of the project…", hint: "The item itself is not deleted", icon: X, onSelect: out! }),
      ]}
    />
  );
}
