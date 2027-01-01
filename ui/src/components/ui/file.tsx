import * as React from "react";
import { Download, File, FileArchive, FileCode, FileText, Film, Image, KeyRound, Music, Table, type LucideIcon } from "lucide-react";

import { canDraw, fileKind, nameParts, type FilePictureKind } from "@/lib/file";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";
import { sayWhen } from "@/lib/values";
import { ActionMenu, type Action } from "./action-menu";
import { Button, IconButton } from "./button";

const SIGNS: Record<FilePictureKind, LucideIcon> = { picture: Image, table: Table, code: FileCode, text: FileText, archive: FileArchive, key: KeyRound, video: Film, sound: Music, file: File };

/** A file's name. One too long for its line is cut in the middle, so that its ending stays. */
export function FileName({ name, className }: { name: string; className?: string }) {
  const [start, end] = nameParts(name);
  return (
    <span className={cn("flex max-w-full min-w-0 overflow-hidden whitespace-pre", className)} title={end ? name : undefined}>
      <span className={end ? "min-w-0 overflow-hidden text-ellipsis whitespace-pre" : "min-w-0 whitespace-pre-wrap wrap-anywhere"}>{start}</span>
      {end && <span className="shrink-0">{end}</span>}
    </span>
  );
}

/** A small picture of a picture. For all else, what it is. */
export function FilePicture({ name, src, className }: { name: string; /** Where the picture is, when it can be drawn. */ src?: string; className?: string }) {
  const [broken, setBroken] = React.useState("");
  const Sign = SIGNS[fileKind(name).picture];
  return (
    <span aria-hidden className={cn("grid size-9 shrink-0 place-items-center overflow-hidden rounded-sm bg-muted text-soft-foreground", className)}>
      {src && broken !== src && canDraw(name)
        ? <img src={src} alt="" loading="lazy" className="size-full object-cover" onError={() => setBroken(src)} />
        : <Sign className="size-4.5" />}
    </span>
  );
}

/** One line of a list of files: its picture, its name, what is said about it, and what can be done with it. */
export function FileLine({ name, src, title, say, below, actions, wide, className }: {
  name: string;
  src?: string;
  /** The name as something to press. */
  title?: React.ReactNode;
  say?: React.ReactNode;
  below?: React.ReactNode;
  actions?: React.ReactNode;
  /** On a phone the actions get a line of their own. */
  wide?: boolean;
  className?: string;
}) {
  return (
    <li className={cn("flex items-center gap-2.5 border-t px-0.5 py-1.75 first:border-t-0", wide && "flex-wrap md:flex-nowrap", className)}>
      <FilePicture name={name} src={src} />
      <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] justify-items-start gap-px">
        {title ?? <FileName name={name} className="font-medium" />}
        {say}
        {below}
      </div>
      {actions && <div className={cn("flex shrink-0 items-center gap-1.5", wide && "basis-full pl-11.5 md:basis-auto md:pl-0")}>{actions}</div>}
    </li>
  );
}

/** A list of files, without a frame of its own. */
export function FileList({ children, label, className }: { children: React.ReactNode; label?: string; className?: string }) {
  return <ul aria-label={label} className={cn("grid grid-cols-[minmax(0,1fr)]", className)}>{children}</ul>;
}

export interface StoredFile {
  name: string;
  size: number;
  /** Where its picture is. */
  src?: string;
  /** Who put it there, and when. */
  by?: string;
  at?: string | Date;
  version?: number;
}

const sayStored = ({ name, size, by, at, version }: StoredFile, now?: Date): string => [
  `${fileKind(name).word}, ${formatBytes(size)}`,
  [by, at && sayWhen(new Date(at), now)].filter(Boolean).join(", "),
  version && version > 1 && `Version ${version}`,
].filter(Boolean).join(". ");

/** A file where it stands: in a folder, on a run, beside a prompt. */
export function StoredFileLine({ file, now, onOpen, onDownload, actions, destructive }: {
  file: StoredFile;
  now?: Date;
  onOpen?: () => void;
  onDownload?: () => void;
  /** What else can be done with it. */
  actions?: Action[];
  destructive?: Action[];
}) {
  const { name } = file;
  return (
    <FileLine
      name={name}
      src={file.src}
      title={onOpen && (
        <Button type="button" variant="link" aria-label={`Open ${name}`} data-focus={`file:${name}`} className="h-auto min-h-control max-w-full min-w-11 justify-start px-0 no-underline hover:underline md:min-h-0 md:min-w-0" onClick={onOpen}>
          <FileName name={name} />
        </Button>
      )}
      say={<span className="max-w-full text-muted-foreground wrap-anywhere">{sayStored(file, now)}</span>}
      actions={(onDownload || actions || destructive) && (
        <>
          {onDownload && <IconButton label={`Download ${name}`} onClick={onDownload}><Download /></IconButton>}
          <ActionMenu label={`More actions for ${name}`} groups={[actions ?? []]} destructive={destructive} />
        </>
      )}
    />
  );
}
