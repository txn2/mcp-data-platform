import { useState } from "react";
import { Copy, Download, ExternalLink, FileText, Folder, Pencil, Trash2, Upload } from "lucide-react";

import type { SiteFile } from "@/api/sites/files";
import { readSiteFile, releaseFileAddress } from "@/api/sites/releases";
import { DEV, type Site } from "@/api/sites/site";
import { AuthImg } from "@/components/AuthImg";
import { Marked } from "@/components/patterns/Marked";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { When } from "@/components/ui/values";
import { saveDownload, useDownload } from "@/components/download/useDownload";
import { copyText } from "@/lib/copyLink";
import { canDraw } from "@/lib/file";
import { formatBytes } from "@/lib/format";
import { plural } from "@/lib/values";
import { PageLink } from "../parts";
import { bareAddress, toFile, type Navigate } from "../words";
import type { FileAsked } from "./FileDialogs";
import { addressPath, baseOf, doesWhat, hasAddress, isPageFile, isTextFile, kindOf } from "./kinds";

const GRID = "grid items-center gap-x-3 border-b px-3 py-1.5 last:border-b-0 grid-cols-[2.5rem_minmax(0,1fr)_auto] md:grid-cols-[2.5rem_minmax(0,3fr)_minmax(0,2fr)_7rem_5rem_8rem_auto]";
/** A picture larger than this is not read only to be shown this small. */
const THUMB_MOST = 2_000_000;

export function FileMark({ site, file, release }: { site: string; file: Pick<SiteFile, "path" | "size">; release: number }) {
  const [failed, setFailed] = useState(false);
  const Icon = kindOf(file.path).icon;
  if (!canDraw(file.path) || file.size > THUMB_MOST || failed) return <span className="grid h-7.5 w-10 place-items-center"><Icon aria-hidden className="size-4.5 text-muted-foreground" /></span>;
  return <AuthImg src={releaseFileAddress(site, release, file.path)} alt="" onLoadFailed={() => setFailed(true)} onError={() => setFailed(true)} className="h-7.5 w-10 rounded-sm border bg-muted object-cover" />;
}

/** What can be done with a file, in its row and on its page. */
export function useFileActions(site: Site, release: number, change: boolean, onAsk: (asked: FileAsked) => void) {
  const download = useDownload();
  const address = site.addresses[DEV] ? bareAddress(site.addresses[DEV]) : "";
  return {
    download,
    of: (path: string, size: number): { groups: Action[][]; destructive: Action[] } => {
      const at = address && hasAddress(path) ? `https://${address}${addressPath(path)}` : "";
      const ask = (kind: FileAsked["kind"]) => () => onAsk({ kind, path, size });
      const fixed = ["_redirects", "index.html", "404.html"].includes(path);
      return {
        groups: [
          [
            ...(at && isPageFile(path) ? [{ id: "web", label: "Open the page in dev", icon: ExternalLink, onSelect: () => void window.open(at, "_blank", "noopener") }] : []),
            { id: "download", label: "Download", icon: Download, onSelect: () => void download.run(baseOf(path), saveDownload((signal) => readSiteFile(site.name, release, path, signal), baseOf(path))) },
            ...(at ? [{ id: "address", label: "Copy address", icon: Copy, onSelect: () => copyText(at, "The address") }] : []),
          ],
          change ? [{ id: "replace", label: "Replace…", icon: Upload, onSelect: ask("replace") }, ...(fixed ? [] : [{ id: "move", label: "Rename or move…", icon: Pencil, onSelect: ask("move") }])] : [],
        ],
        destructive: change ? [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: ask("delete") }] : [],
      };
    },
  };
}
export type FileActions = ReturnType<typeof useFileActions>;

interface FileRowProps {
  site: Site;
  file: SiteFile;
  release: number;
  /** Its whole path is its name here, with these words marked. */
  find?: string;
  change: boolean;
  actions: FileActions;
  onNavigate: Navigate;
}

/** One file. Its name was given by somebody else, so it is only text. */
export function FileRow({ site, file: f, release, find, change, actions, onNavigate }: FileRowProps) {
  const name = find === undefined ? f.name : f.path;
  const does = doesWhat(f.path);
  const { word } = kindOf(f.path);
  const { groups, destructive } = actions.of(f.path, f.size);
  const open: Action = { id: "open", label: change && isTextFile(f.path, f.content_type) ? "Edit" : "Open", icon: FileText, onSelect: () => onNavigate(toFile(site.name, f.path)) };
  return (
    <li className={GRID}>
      <FileMark site={site.name} file={f} release={release} />
      <span className="min-w-0">
        <PageLink to={toFile(site.name, f.path)} onNavigate={onNavigate} className="font-medium"><span className="min-w-0 wrap-anywhere">{find ? <Marked text={name} find={find} /> : name}</span></PageLink>
        <span className="block text-muted-foreground md:hidden">{word}, {formatBytes(f.size)}{f.changed_at && <>, <Changed file={f} /></>}{does && `. ${does}`}</span>
      </span>
      <span className="text-muted-foreground max-md:hidden">{does}</span>
      <span className="max-md:hidden">{word}</span>
      <span className="text-right tabular-nums max-md:hidden">{formatBytes(f.size)}</span>
      <span className="max-md:hidden">{f.changed_at && <Changed file={f} />}</span>
      <ActionMenu label={`More actions for ${name}`} groups={[[open, ...groups[0]!], ...groups.slice(1)]} destructive={destructive} />
    </li>
  );
}

const Changed = ({ file: f }: { file: SiteFile }) => <><When at={f.changed_at!} />{f.before && " or earlier"}</>;

export function FolderRow({ folder: f, does, change, to, onOpen, onAsk }: { folder: { name: string; path: string; files: number }; does: string; change: boolean; to: string; onOpen: () => void; onAsk: (asked: FileAsked) => void }) {
  const many = f.files > 500 ? "The folder has more than 500 files. Delete its sub-folders individually." : undefined;
  return (
    <li className={GRID}>
      <span className="grid h-7.5 w-10 place-items-center"><Folder aria-hidden className="size-4.5 text-muted-foreground" /></span>
      <span className="min-w-0">
        <PageLink to={to} onNavigate={() => onOpen()} className="font-medium"><span className="min-w-0 wrap-anywhere">{f.name}</span></PageLink>
        <span className="block text-muted-foreground md:hidden">{plural(f.files, "file")}{does && `. ${does}`}</span>
      </span>
      <span className="text-muted-foreground max-md:hidden">{does}</span>
      <span className="max-md:hidden">Folder</span>
      <span className="text-right whitespace-nowrap tabular-nums max-md:hidden">{plural(f.files, "file")}</span>
      <span className="max-md:hidden" />
      {change
        ? <ActionMenu label={`More actions for folder ${f.name}`} groups={[[{ id: "upload", label: "Upload into this folder…", icon: Upload, onSelect: () => onAsk({ kind: "upload", path: f.path }) }]]} destructive={[{ id: "delete", label: "Delete folder…", icon: Trash2, reason: many, onSelect: () => onAsk({ kind: "delete", path: f.path, files: f.files }) }]} />
        : <span />}
    </li>
  );
}
