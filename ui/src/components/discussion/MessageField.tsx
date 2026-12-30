import { useRef, useState, type ClipboardEvent, type ReactNode, type RefObject } from "react";
import { FolderOpen, Monitor, Paperclip } from "lucide-react";

import { useDiscussionPlace } from "@/api/portal/hooks/discussion";
import type { FeedbackTarget } from "@/api/portal/types";
import { MentionTextarea } from "@/components/feedback/MentionTextarea";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { FileInput, useFileDrop } from "@/components/ui/upload-area";
import { useIsMobile } from "@/hooks/useIsMobile";
import { cn } from "@/lib/utils";
import { pastedName, type Attachments } from "./attachments";
import { WaitingFiles } from "./Files";
import { FromResources } from "./FromResources";

interface FieldProps {
  target: FeedbackTarget;
  value: string;
  onChange: (value: string) => void;
  label: string;
  placeholder?: string;
  rows?: number;
  required?: boolean;
  near?: string[];
  /** One line and nothing around it, until something is written. */
  folded?: boolean;
  /** The text is not Markdown. */
  plain?: boolean;
  /** Left out where a message takes no files. */
  files?: Attachments;
  areaRef?: RefObject<HTMLTextAreaElement | null>;
  onSend?: () => void;
  onEscape?: () => void;
  /** Why it was not sent. */
  failure?: ReactNode;
  /** What stands at the end of the row under the box: the buttons. */
  children?: ReactNode;
}

/** The files on the clipboard. Text that comes with a picture, as from a spreadsheet, is pasted as text. */
function pastedFiles(e: ClipboardEvent) {
  const files = Array.from(e.clipboardData.files);
  if (files.length === 0 || e.clipboardData.getData("text/plain")) return [];
  return files.map((file) => ({ file, name: pastedName(file), size: file.size }));
}

/** Files that are dropped on something or pasted into it. */
function useGiven(attach: Attachments | undefined) {
  const { over, drop } = useFileDrop((picked) => attach?.add(picked), !attach);
  const paste = (e: ClipboardEvent) => {
    const pasted = attach ? pastedFiles(e) : [];
    if (pasted.length === 0) return;
    e.preventDefault();
    attach!.add(pasted);
  };
  return { over, given: { ...drop, onPaste: paste } };
}

/**
 * The box a message of any discussion is written in: Markdown with formatting
 * and a preview, @ for people, # for work items, and in a project's discussion
 * files, by the button, dropped on it or pasted (#3595, #3596).
 */
export function MessageField({ target, value, onChange, label, folded, plain, files, areaRef, failure, rows = 3, children, ...box }: FieldProps) {
  const place = useDiscussionPlace(target);
  const attach = place && files;
  const { over, given } = useGiven(attach);
  // On a phone the box starts low and grows with the text: the rest of the screen is what is answered.
  const phone = useIsMobile();
  const size = folded ? { rows: 1, className: "min-h-control" } : { rows: phone ? 1 : rows, tools: !plain, className: "max-md:min-h-control" };
  return (
    <div {...given} className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] rounded-md border border-input bg-card focus-within:border-ring", over && "border-dashed border-primary bg-selected")} data-testid="message-field">
      <MentionTextarea {...box} {...size} bare plain={plain} areaRef={areaRef} target={target} value={value} onChange={onChange} aria-label={label} />
      {files && <WaitingFiles files={files} />}
      {failure && <p role="alert" className="px-3 pb-1.5 text-destructive">{failure}</p>}
      {!folded && <Foot project={place?.project_id} attach={attach}>{children}</Foot>}
    </div>
  );
}

/** The row under the box: adding files, and what the message is sent with. */
function Foot({ project, attach, children }: { project?: string; attach?: Attachments; children?: ReactNode }) {
  if (!attach && !children) return null;
  return (
    <div className="flex flex-wrap items-center gap-2 border-t px-1.5 py-1.5">
      {attach && project && <Attach project={project} files={attach} />}
      {attach && <span className="text-xs text-muted-foreground max-md:hidden">or drop files here, or paste a picture</span>}
      <span className="ml-auto flex flex-wrap items-center justify-end gap-2">{attach?.busy && <Uploading />}{children}</span>
    </div>
  );
}

const Uploading = () => <span role="status" className="text-xs text-muted-foreground">Uploading…</span>;

function Attach({ project, files }: { project: string; files: Attachments }) {
  const [choosing, setChoosing] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild><Button type="button" variant="ghost"><Paperclip aria-hidden />Attach</Button></DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-68">
          <DropdownMenuItem onSelect={() => input.current?.click()}><Monitor aria-hidden />From this computer…</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setChoosing(true)}><FolderOpen aria-hidden /><span className="grid"><span>From Resources…</span><span className="text-xs text-muted-foreground">A file the project already has</span></span></DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <FileInput ref={input} label="Files to attach" onFiles={files.add} />
      {choosing && <FromResources project={project} onChoose={files.attach} onClose={() => setChoosing(false)} />}
    </>
  );
}
