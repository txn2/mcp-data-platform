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
import type { Picked } from "@/lib/upload";
import { writeAt } from "@/lib/writeAt";
import { ownNames, pastedName, type Attachments, type Ready } from "./attachments";
import { WaitingFiles } from "./Files";
import { FromResources } from "./FromResources";
import { PictureNotes } from "./PictureNotes";
import { holdFor, isPicture, placeAt, placed, placedIn, without } from "./placed";
import type { useWriting } from "./useWriting";

interface FieldProps {
  target: FeedbackTarget;
  value: string;
  onChange: (value: string) => void;
  label: string;
  placeholder?: string;
  rows?: number;
  required?: boolean;
  near?: string[];
  /** One line and nothing around it, until somebody goes to write. */
  folded?: boolean;
  /** Starts as one line on a phone, where the rest of the screen is what is answered. */
  low?: boolean;
  /** The text is not Markdown. */
  plain?: boolean;
  /** Left out where a message takes no files. */
  files?: Attachments;
  notes?: ReturnType<typeof useWriting>["notes"];
  areaRef?: RefObject<HTMLTextAreaElement | null>;
  onSend?: () => void;
  onEscape?: () => void;
  /** Why it was not sent. */
  failure?: ReactNode;
  /** What stands at the end of the row under the box: the buttons. */
  children?: ReactNode;
}

/** The files on the clipboard. Text that comes with a picture, as from a spreadsheet, is pasted as text. */
function pastedFiles(e: ClipboardEvent): Picked[] {
  if (e.clipboardData.getData("text/plain")) return [];
  return Array.from(e.clipboardData.files, (file) => ({ file, name: pastedName(file), size: file.size }));
}

/** Files that are dropped on something or pasted into it. */
export function useGiven(attach: Attachments | undefined, add: (picked: Picked[]) => void) {
  const { over, drop } = useFileDrop(add, !attach);
  const paste = (e: ClipboardEvent) => {
    const pasted = attach ? pastedFiles(e) : [];
    if (pasted.length === 0) return;
    e.preventDefault();
    add(pasted);
  };
  return { over, given: { ...drop, onPaste: paste } };
}

/** Puts files into a message. A picture goes where the cursor is, any other file stays under the text. */
function useAdding({ value, onChange, plain }: Pick<FieldProps, "value" | "onChange" | "plain">, area: RefObject<HTMLTextAreaElement | null>, attach?: Attachments) {
  const drawn = (name: string) => !plain && isPicture(name);
  const put = (pictures: string[]) => {
    if (pictures.length === 0) return;
    const next = placeAt(value, area.current?.selectionStart ?? value.length, pictures);
    writeAt(area.current, () => onChange(next.text), next.at);
  };
  const add = (picked: Picked[]) => {
    if (!attach) return;
    let taken = [value, ...[...attach.moving, ...attach.ready].map((f) => f.held)].join("\n");
    const named = ownNames(picked, attach).map((p) => {
      if (!drawn(p.name)) return p;
      const held = holdFor(p.name, taken);
      taken += held;
      return { ...p, held };
    });
    // Only what is on its way has a place in the text.
    put(attach.add(named).flatMap((f) => f.held ?? []));
  };
  const attachKnown = (chosen: Ready[]) => put((attach?.attach(chosen) ?? []).filter((f) => drawn(f.name)).map(placed));
  return { add, attachKnown };
}

/** How high the box is. In an answer on a phone it starts low and grows with the text: the rest of the screen is what is answered. */
function useSize({ folded, low, plain, rows = 3 }: Pick<FieldProps, "folded" | "low" | "plain" | "rows">) {
  const phone = useIsMobile();
  if (folded) return { rows: 1, className: "min-h-control" };
  return { rows: phone && low ? 1 : rows, tools: !plain, className: low ? "max-md:min-h-control" : undefined };
}

const FRAME = "grid min-w-0 grid-cols-[minmax(0,1fr)] rounded-md border border-input bg-card focus-within:border-ring";

/**
 * The box a message of any discussion is written in: Markdown with formatting
 * and a preview, @ for people, # for work items, and in a project's discussion
 * files, by the button, dropped on it or pasted (#3595, #3596).
 */
export function MessageField(props: FieldProps) {
  const { target, value, onChange, label, folded, low: _low, plain, files, notes, areaRef, failure, rows: _rows, children, ...box } = props;
  const place = useDiscussionPlace(target);
  const attach = place && files;
  const own = useRef<HTMLTextAreaElement>(null);
  const area = areaRef ?? own;
  const { add, attachKnown } = useAdding(props, area, attach);
  const { over, given } = useGiven(attach, add);
  const picking = usePicking(attach && place.project_id, add, attachKnown);
  return (
    <div {...given} className={cn(FRAME, over && "border-dashed border-primary bg-selected")} data-testid="message-field">
      <MentionTextarea {...box} {...useSize(props)} bare plain={plain} areaRef={area} target={target} value={value} onChange={onChange} aria-label={label} picture={picking.asking} />
      {files && <WaitingFiles files={files} placed={plain ? NONE : placedIn(value)} onDrop={(f) => onChange(without(value, f.held))} />}
      <PictureNotes notes={notes} />
      {failure && <p role="alert" className="px-3 pb-1.5 text-destructive">{failure}</p>}
      {!folded && <Foot asking={picking.asking} busy={attach?.busy}>{children}</Foot>}
      {picking.parts}
    </div>
  );
}

const NONE: ReadonlySet<string> = new Set();

type Asking = (button: ReactNode) => ReactNode;

/** The row under the box: adding files, and what the message is sent with. */
function Foot({ asking, busy, children }: { asking?: Asking; busy?: boolean; children?: ReactNode }) {
  if (!asking && !children) return null;
  return (
    <div className="flex flex-wrap items-center gap-2 border-t px-1.5 py-1.5">
      {asking?.(<Button type="button" variant="ghost"><Paperclip aria-hidden />Attach</Button>)}
      {asking && <span className="text-xs text-muted-foreground max-md:hidden">or drop files here, or paste a picture</span>}
      <span className="ml-auto flex flex-wrap items-center justify-end gap-2">{busy && <Uploading />}{children}</span>
    </div>
  );
}

const Uploading = () => <span role="status" className="text-xs text-muted-foreground">Uploading…</span>;

/** Asks where a file comes from: `asking` puts the question on a button, and `parts` is what answers it. */
function usePicking(project: string | undefined, onFiles: (picked: Picked[]) => void, onChoose: (files: Ready[]) => void): { asking?: Asking; parts?: ReactNode } {
  const [choosing, setChoosing] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  if (!project) return {};
  return {
    asking: (button) => (
      <DropdownMenu>
        <DropdownMenuTrigger asChild>{button}</DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-68">
          <DropdownMenuItem onSelect={() => input.current?.click()}><Monitor aria-hidden />From this computer…</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setChoosing(true)}><FolderOpen aria-hidden /><span className="grid"><span>From Resources…</span><span className="text-xs text-muted-foreground">A file the project already has</span></span></DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    ),
    parts: (
      <>
        <FileInput ref={input} label="Files to attach" onFiles={onFiles} />
        {choosing && <FromResources project={project} onChoose={onChoose} onClose={() => setChoosing(false)} />}
      </>
    ),
  };
}
