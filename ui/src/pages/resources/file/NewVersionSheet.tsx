import { useRef, useState, type ReactNode } from "react";
import { FileText, Upload, X } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";

import { againFiles, type FileRow } from "@/api/portal/hooks/resourceList";
import { useUploadLimit } from "@/api/portal/hooks/uploadLimit";
import { useItemUses } from "@/api/portal/hooks/whoCanOpen";
import { Button, IconButton } from "@/components/ui/button";
import { ProgressBar } from "@/components/ui/job";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { PickFiles, useFileDrop } from "@/components/ui/upload-area";
import { When } from "@/components/ui/values";
import { useIsMobile } from "@/hooks/useIsMobile";
import { endingOf } from "@/lib/file";
import { formatBytes } from "@/lib/format";
import { toast } from "@/lib/toast";
import type { Picked } from "@/lib/upload";
import { cn } from "@/lib/utils";
import { sendFile } from "../bulk/send";
import { FileThumb } from "../parts/FileThumb";

export type Versioned = Pick<FileRow, "id" | "name" | "filename" | "size_bytes" | "updated_at" | "content_type" | "has_thumbnail" | "has_dark_thumbnail"> & { version?: number };

const DIFFERENT = "Choose a file of the same kind, or upload this one as a file of its own.";

type Wrong = { title: string; text: string } | null;

/** Why this one cannot be the new version, or "". */
function whyNot(file: Picked, now: Versioned, max: number, used: boolean): Wrong {
  if (file.size > max) return { title: `This file is larger than ${formatBytes(max)}.`, text: "Choose a smaller file." };
  const [had, has] = [endingOf(now.filename), endingOf(file.name)];
  if (!had || same(had, has)) return null;
  return { title: "This is another kind of file.", text: `“${now.name}” ends in .${had}, but you chose a file ${has ? `that ends in .${has}` : "without an ending"}.${used ? " Items that use this file could not display it." : ""} ${DIFFERENT}` };
}
const ALIKE = [["jpg", "jpeg"], ["htm", "html"], ["yml", "yaml"], ["md", "markdown"]];
const same = (a: string, b: string) => a === b || ALIKE.some((l) => l.includes(a) && l.includes(b));

function Side({ title, picture, name, children, action }: { title: string; picture: ReactNode; name: string; children: ReactNode; action?: ReactNode }) {
  return (
    <section className="grid min-w-0 content-start gap-1.5">
      <h3 className="font-semibold">{title}</h3>
      <div className="flex min-w-0 items-center gap-2.5 rounded-md border p-2.5">
        {picture}
        <div className="min-w-0 flex-1"><div className="font-medium wrap-anywhere">{name}</div><div className="text-muted-foreground">{children}</div></div>
        {action}
      </div>
    </section>
  );
}

function useSend(file: Versioned, onDone: () => void) {
  const qc = useQueryClient();
  const [share, setShare] = useState<number | null>(null);
  const [failed, setFailed] = useState("");
  const stop = useRef<AbortController>(null);
  const send = async (picked: Picked, why: string) => {
    const cut = new AbortController();
    stop.current = cut;
    setFailed("");
    setShare(0);
    const form = new FormData();
    // The server reads the file as it arrives, so what is said about it comes first.
    if (why) form.set("change_summary", why);
    form.set("file", picked.file!, picked.name);
    const answer = await sendFile(form, (n) => setShare(n), undefined, cut.signal, file.id);
    setShare(null);
    if (cut.signal.aborted) return;
    if (!answer.ok) return setFailed(answer.status === 0 ? "The connection dropped. The file you chose is still here." : answer.error!);
    againFiles(qc);
    toast({ text: `New version of “${file.name}” uploaded` });
    onDone();
  };
  return { share, failed, send, stop: () => stop.current?.abort() };
}

/** The new file once it is chosen, and until then the place to choose it. */
function NewSide({ picked, max, busy, onTake }: { picked: Picked | null; max: number; busy: boolean; onTake: (file: Picked | null) => void }) {
  const phone = useIsMobile();
  if (!picked) {
    return (
      <section className="grid content-start gap-1.5">
        <h3 className="font-semibold">New</h3>
        <div className="grid justify-items-center gap-1.5 rounded-md border border-dashed p-3">
          <PickFiles onFiles={([first]) => onTake(first!)} focus="choose"><Upload />Choose a file</PickFiles>
          <span className="text-xs text-muted-foreground">{phone ? "" : "or drop it here. "}Up to {formatBytes(max)}</span>
        </div>
      </section>
    );
  }
  const picture = <span className="grid size-9 place-items-center rounded-sm bg-muted text-muted-foreground"><FileText aria-hidden className="size-4.5" /></span>;
  const off = busy ? null : <IconButton variant="ghost" size="icon-sm" label="Remove this file" onClick={() => onTake(null)}><X aria-hidden /></IconButton>;
  return <Side title="New" picture={picture} name={picked.name} action={off}>{picked.size ? formatBytes(picked.size) : "Empty"}</Side>;
}

/** What stands in the way of the chosen file, and what it does where it is used. */
function Notes({ picked, wrong, used }: { picked: Picked | null; wrong: Wrong; used: boolean }) {
  return (
    <>
      {picked?.size === 0 && <Note tone="warn" title="The new file is empty.">{used && "Items that use this file will show no content. "}Check the file before you upload it.</Note>}
      {wrong && <Note tone="error" title={wrong.title}>{wrong.text}</Note>}
      <p className="text-muted-foreground">{used && "Items that use this file show the new version at once. "}The file keeps its name and its address, and the version there is now stays under Versions.</p>
    </>
  );
}

const Sending = ({ onStop }: { onStop: () => void }) => <><Button type="button" variant="outline" onClick={onStop}>Stop</Button><Button type="submit" busy="Uploading…">Make it the new version</Button></>;
const Ready = ({ again, no, onClose }: { again: boolean; no?: string; onClose: () => void }) => <><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={no}>{again ? "Try again" : "Make it the new version"}</Button></>;

const whatStops = (picked: Picked | null, wrong: Wrong) => (picked ? wrong?.title : "Choose the new file first.");

const nowSaid = ({ version, size_bytes }: Versioned) => [version && `Version ${version}`, formatBytes(size_bytes)].filter(Boolean).join(", ");

/** The file there is and the one that takes its place, side by side, before anything is sent. */
export function NewVersionSheet({ file, onClose, onDone }: { file: Versioned; onClose: () => void; onDone: () => void }) {
  const [picked, setPicked] = useState<Picked | null>(null);
  const [why, setWhy] = useState("");
  const max = useUploadLimit();
  const used = Boolean(useItemUses("resources", file.id).data?.used_by.total);
  const { share, failed, send, stop } = useSend(file, onDone);
  const busy = share !== null;
  const { over, drop } = useFileDrop(([first]) => { if (first) setPicked(first); }, busy);
  const wrong = picked && whyNot(picked, file, max, used);
  const no = whatStops(picked, wrong);
  return (
    <Sheet
      open
      onClose={busy ? stop : onClose}
      title="New version"
      about={<span className="wrap-anywhere">{file.name}</span>}
      dirty={!busy && picked !== null}
      question={{ title: "Close without uploading?", text: "The file you chose is not uploaded.", leave: "Close", stay: "Go back" }}
      failure={failed && <Note tone="error" title="It was not uploaded.">{failed}</Note>}
      onSubmit={() => { if (picked && !no && !busy) void send(picked, why.trim()); }}
      footer={busy ? <Sending onStop={stop} /> : <Ready again={Boolean(failed)} no={no} onClose={onClose} />}
    >
      <div {...drop} className={cn("grid gap-3 rounded-md md:grid-cols-2", over && "outline-2 outline-dashed outline-offset-4 outline-ring")}>
        <Side title="Now" picture={<FileThumb file={file} small />} name={file.name}>{nowSaid(file)}, <When at={file.updated_at} /></Side>
        <NewSide picked={picked} max={max} busy={busy} onTake={setPicked} />
      </div>
      <Notes picked={picked} wrong={wrong} used={used} />
      <TextField label="Describe the change" max={300} example="with the numbers of December" value={why} onChange={setWhy} />
      {busy && <ProgressBar label="Uploading" share={share * 100} />}
    </Sheet>
  );
}
