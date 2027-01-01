import type { ReactNode } from "react";
import { FileX, RotateCcw, TriangleAlert, X } from "lucide-react";

import type { EventFile } from "@/api/portal/types";
import { AuthImg } from "@/components/AuthImg";
import { Button, IconButton } from "@/components/ui/button";
import { FileName, FilePicture } from "@/components/ui/file";
import { ProgressBar } from "@/components/ui/job";
import { canDraw, fileKind } from "@/lib/file";
import { contentOf, pageOf } from "@/lib/filePlace";
import { formatBytes } from "@/lib/format";
import type { UploadFile } from "@/lib/upload";
import { cn } from "@/lib/utils";
import { MOST_FILES, type Attachments } from "./attachments";

const CHIP = "flex max-w-full min-w-0 items-center gap-2 rounded-md border bg-card px-2 py-1.5 text-left md:max-w-72";

export const sayKind = (name: string, size?: number): string => [fileKind(name).word, size && formatBytes(size)].filter(Boolean).join(", ");

const NONE: ReadonlySet<string> = new Set();

/** The files of a message that is being written: how far each is, and taking it out. */
export function WaitingFiles({ files, placed = NONE, onDrop, what = "comment" }: { files: Attachments; /** The ones that stand in the text, which are seen there. */ placed?: ReadonlySet<string>; /** One that was still on its way was taken out. */ onDrop?: (file: UploadFile) => void; what?: "comment" | "message" }) {
  const { moving, over } = files;
  const ready = files.ready.filter((f) => !placed.has(f.id));
  if (ready.length + moving.length === 0 && !over) return null;
  return (
    <div className="px-3 pb-2">
      <ul aria-label="Attached files" className="flex flex-wrap gap-2">
        {ready.map((f) => (
          <Chip key={f.id} name={f.name} say={`${sayKind(f.name, f.size)}${f.library ? ", from Resources" : ""}`} onDrop={() => files.drop(f.id)} />
        ))}
        {moving.map((f) => <Moving key={f.id} file={f} onAgain={() => files.again(f.id)} onDrop={() => { files.drop(f.id); onDrop?.(f); }} />)}
      </ul>
      {over && <p role="alert" className="mt-1 text-xs text-destructive">A {what} takes at most {MOST_FILES} files. The others were left out.</p>}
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
      <NoFile name={f.name}>{GONE[f.unavailable]}</NoFile>
    );
  }
  return <FileCard name={f.name} size={f.size_bytes} drawn={canDraw(f.name, f.mime_type) ? contentOf(f) : undefined} href={pageOf(f)} />;
}

interface FileCardProps {
  name: string;
  size?: number;
  /** The content of a picture, which then shows. */
  drawn?: string;
  /** Where it opens, in a tab of its own. "" where it is not there any longer. */
  href: string;
  /** What a press does instead of opening it. */
  onSave?: () => void;
}

/** A file that came with a message. */
export function FileCard({ name, size, drawn, href, onSave }: FileCardProps) {
  if (!href) return <NoFile name={name}>No longer available</NoFile>;
  const link = { href, target: "_blank", rel: "noopener", "aria-label": `${onSave ? "Download" : "Open"} ${name}`, onClick: onSave && ((e: React.MouseEvent) => { e.preventDefault(); onSave(); }) };
  if (drawn) {
    return (
      <Button asChild variant="outline" className="grid h-auto max-w-full gap-1 p-1 whitespace-normal">
        <a {...link}>
          <AuthImg src={drawn} alt={name} loading="lazy" className="max-h-60 min-h-12 max-w-full rounded-sm object-contain md:max-w-90" />
          <span className="flex min-w-0 items-center gap-1.5 px-1 text-xs font-normal"><FileName name={name} /><span className="shrink-0 text-muted-foreground">{size ? formatBytes(size) : ""}</span></span>
        </a>
      </Button>
    );
  }
  return (
    <Button asChild variant="outline" className={cn(CHIP, "h-auto font-normal")}>
      <a {...link}>
        <FilePicture name={name} className="size-7" />
        <span className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)]"><FileName name={name} className="font-medium" /><span className="text-xs text-muted-foreground">{sayKind(name, size)}</span></span>
      </a>
    </Button>
  );
}

/** What is left of a file that is not there, and why. */
const NoFile = ({ name, children }: { name?: string; children: ReactNode }) => (
  <span className={cn(CHIP, "border-dashed text-muted-foreground")}>
    <FileX aria-hidden className="size-4 shrink-0" />
    <span className="grid min-w-0 grid-cols-[minmax(0,1fr)]"><span>{children}</span>{name && <FileName name={name} className="text-xs" />}</span>
  </span>
);
