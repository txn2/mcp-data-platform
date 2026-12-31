import { FileX, RotateCcw, TriangleAlert, X } from "lucide-react";

import type { EventFile } from "@/api/portal/types";
import { AuthImg } from "@/components/AuthImg";
import { Button, IconButton } from "@/components/ui/button";
import { FileName, FilePicture } from "@/components/ui/file";
import { ProgressBar } from "@/components/ui/job";
import { canDraw, fileKind } from "@/lib/file";
import { formatBytes } from "@/lib/format";
import { inBase } from "@/lib/inApp";
import type { UploadFile } from "@/lib/upload";
import { cn } from "@/lib/utils";
import type { Attachments } from "./attachments";

const CHIP = "flex max-w-full min-w-0 items-center gap-2 rounded-md border bg-card px-2 py-1.5 text-left md:max-w-72";

export const sayKind = (name: string, size?: number): string => [fileKind(name).word, size && formatBytes(size)].filter(Boolean).join(", ");

/** The files of a message that is being written: how far each is, and taking it out. */
export function WaitingFiles({ files, placed, onDrop }: { files: Attachments; /** The ones that stand in the text, which are seen there. */ placed: ReadonlySet<string>; /** One that was still on its way was taken out. */ onDrop: (file: UploadFile) => void }) {
  const { moving, over } = files;
  const ready = files.ready.filter((f) => !placed.has(f.id));
  if (ready.length + moving.length === 0 && !over) return null;
  return (
    <div className="px-3 pb-2">
      <ul aria-label="Attached files" className="flex flex-wrap gap-2">
        {ready.map((f) => (
          <Chip key={f.id} name={f.name} say={`${sayKind(f.name, f.size)}${f.library ? ", from Resources" : ""}`} onDrop={() => files.drop(f.id)} />
        ))}
        {moving.map((f) => <Moving key={f.id} file={f} onAgain={() => files.again(f.id)} onDrop={() => { files.drop(f.id); onDrop(f); }} />)}
      </ul>
      {over && <p role="alert" className="mt-1 text-xs text-destructive">A comment takes at most 20 files. The others were left out.</p>}
    </div>
  );
}

function Moving({ file: f, onAgain, onDrop }: { file: UploadFile; onAgain: () => void; onDrop: () => void }) {
  if (f.why) return <Chip bad name={f.name} say={`${f.why}.`} onDrop={onDrop} onAgain={f.state === "failed" ? onAgain : undefined} />;
  const share = Math.round(f.share * 100);
  return <Chip name={f.name} say={<><span>{share}%</span><ProgressBar label={`Uploading ${f.name}`} share={share} /></>} onDrop={onDrop} />;
}

function Chip({ name, say, bad, onAgain, onDrop }: { name: string; say: React.ReactNode; bad?: boolean; onAgain?: () => void; onDrop: () => void }) {
  return (
    <li className={cn(CHIP, "pr-0.5", bad && "border-destructive")}>
      {bad ? <TriangleAlert aria-hidden className="size-4 shrink-0 text-destructive" /> : <FilePicture name={name} className="size-6" />}
      <span className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)]">
        <FileName name={name} className="font-medium" />
        <span role={bad ? "alert" : undefined} className={cn("grid text-xs wrap-anywhere", bad ? "text-destructive" : "text-muted-foreground")}>{say}</span>
      </span>
      {onAgain && <IconButton label={`Upload ${name} again`} size="icon-sm" onClick={onAgain}><RotateCcw aria-hidden /></IconButton>}
      <IconButton label={`Take ${name} out`} size="icon-sm" onClick={onDrop}><X aria-hidden /></IconButton>
    </li>
  );
}

const GONE = { deleted: "This file was deleted", no_access: "You do not have access to this file" };
/** The page of a file, which is its viewer. It opens only for who may read it. */
export const pageOf = (f: Pick<EventFile, "resource_id">) => inBase(`/resources/${encodeURIComponent(f.resource_id)}`);
export const contentOf = (f: Pick<EventFile, "resource_id">) => `/api/v1/resources/${encodeURIComponent(f.resource_id)}/content`;

/** The files that came with a comment. A picture shows, any other file says what it is. */
export function CommentFiles({ files: all = [], placed }: { files?: EventFile[]; /** The ones that stand in the text, which are seen there. */ placed: ReadonlySet<string> }) {
  const files = all.filter((f) => !placed.has(f.resource_id));
  if (files.length === 0) return null;
  return (
    <ul aria-label="Files" className="mt-1.5 flex flex-wrap items-start gap-2">
      {files.map((f) => <li key={f.resource_id} className="max-w-full min-w-0"><OneFile file={f} /></li>)}
    </ul>
  );
}

function OneFile({ file: f }: { file: EventFile }) {
  if (f.unavailable) {
    return (
      <span className={cn(CHIP, "border-dashed text-muted-foreground")}>
        <FileX aria-hidden className="size-4 shrink-0" />
        <span className="grid min-w-0 grid-cols-[minmax(0,1fr)]"><span>{GONE[f.unavailable]}</span>{f.name && <FileName name={f.name} className="text-xs" />}</span>
      </span>
    );
  }
  if (canDraw(f.name)) {
    return (
      <Button asChild variant="outline" className="grid h-auto max-w-full gap-1 p-1 whitespace-normal">
        <a href={pageOf(f)} target="_blank" rel="noopener" aria-label={`Open ${f.name}`}>
          <AuthImg src={contentOf(f)} alt={f.name} loading="lazy" className="max-h-60 min-h-12 max-w-full rounded-sm object-contain md:max-w-90" />
          <span className="flex min-w-0 items-center gap-1.5 px-1 text-xs font-normal"><FileName name={f.name} /><span className="shrink-0 text-muted-foreground">{f.size_bytes ? formatBytes(f.size_bytes) : ""}</span></span>
        </a>
      </Button>
    );
  }
  return (
    <Button asChild variant="outline" className={cn(CHIP, "h-auto font-normal")}>
      <a href={pageOf(f)} target="_blank" rel="noopener" aria-label={`Open ${f.name}`}>
        <FilePicture name={f.name} className="size-7" />
        <span className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)]"><FileName name={f.name} className="font-medium" /><span className="text-xs text-muted-foreground">{sayKind(f.name, f.size_bytes)}</span></span>
      </a>
    </Button>
  );
}
