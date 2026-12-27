import * as React from "react";
import { createPortal } from "react-dom";
import { CircleCheck, WifiOff } from "lucide-react";

import { ConfirmDialog } from "@/components/ConfirmDialog";
import { useFocusAfter } from "@/lib/boardFocus";
import { formatBytes } from "@/lib/format";
import { toast } from "@/lib/toast";
import { isShort, sayResult, sizeOf, willGo, type UploadFile, type UploadWords } from "@/lib/upload";
import { roomFor, type Uploading } from "@/lib/uploadRun";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { Button } from "./button";
import { Note } from "./say";
import { UploadArea, useFileDrop, type UploadAreaProps } from "./upload-area";
import { UploadList, UploadProgress } from "./upload-list";

export interface UploadProps extends UploadWords {
  /** The files and the way to send them (lib/uploadRun). */
  upload: Uploading;
  /** "Add files to Photos" */
  title?: string;
  folders?: boolean;
  camera?: boolean;
  /** Files are held over the page, which takes them itself (useFileDrop). Without it, they are dropped on this part. */
  over?: boolean;
  /** "Show them in the folder", once files have arrived. */
  doneLabel?: string;
  /** Closes it, or shows the files that arrived. In a form, sends the answers without what is missing. */
  onDone: (files: UploadFile[]) => void;
  /** Sends the answers of a form that has no files. */
  onSendWithout?: () => void;
  /** Around it there is no frame yet. */
  plain?: boolean;
  /** The foot of the sheet it is in: its buttons stand there, in view however long the list is. Null until it is drawn. */
  foot?: HTMLElement | null;
  /** Closes the sheet before anything is sent. Its button stands with the others. */
  onCancel?: () => void;
  className?: string;
}

const count = (n: number) => n.toLocaleString("en-US");
type Counts = ReturnType<typeof counted>;

function counted(files: UploadFile[]) {
  return {
    files: files.length,
    taken: files.filter((f) => f.state !== "refused").length,
    ready: files.filter(willGo),
    out: files.filter((f) => f.state === "refused" || (f.state === "ready" && f.take === "skip")).length,
    short: files.filter(isShort).length,
    failed: files.filter((f) => f.state === "failed").length,
    done: files.filter((f) => f.state === "done").length,
    moving: files.filter((f) => f.state === "waiting" || f.state === "sending").length,
  };
}

/** What stopping does, before it is done. */
function StopQuestion({ open, onOpenChange, counts, form, onStop }: { open: boolean; onOpenChange: (open: boolean) => void; counts: Counts; form?: boolean; onStop: () => void }) {
  return (
    <ConfirmDialog
      // Work that ends takes the question about it along.
      open={open && counts.moving > 0}
      onOpenChange={onOpenChange}
      title={form ? "Cancel sending?" : "Cancel the upload?"}
      description={form
        ? "Nothing will be sent. Your entries and files are kept on this page."
        : `${plural(counts.done, "file is", "files are")} already uploaded and will be kept. ${plural(counts.moving, "file is", "files are")} not uploaded yet.`}
      confirmLabel={form ? "Cancel sending" : "Cancel upload"}
      cancelLabel="Continue"
      onConfirm={onStop}
    />
  );
}

/** What stands in the way of all of it. */
function Notices({ upload, full, need }: { upload: Uploading; full: boolean; need: number }) {
  const { shown, rules } = upload;
  return (
    <>
      {full && <Note tone="error" title="Not enough storage">The files need {formatBytes(need)} and {formatBytes(rules.room ?? 0)} is available. Remove some files or contact an administrator.</Note>}
      {shown.offline && shown.running && (
        <div role="alert" className="flex gap-2.5 rounded-md bg-warn-surface px-3 py-2.5"><WifiOff aria-hidden className="mt-0.5 size-4 shrink-0 text-warn" /><span><b>You are offline.</b> The upload resumes automatically when you are online again.</span></div>
      )}
      {shown.over > 0 && <Note tone="warn" title={`${plural(shown.over, "file")} skipped.`}>Up to {count(rules.maxCount)} at a time.</Note>}
    </>
  );
}

/** What came of it. */
function Ended({ files, words }: { files: UploadFile[]; words: UploadWords }) {
  const { title, rest, bad } = sayResult(files, words);
  const said = <><b tabIndex={-1} data-focus="result" className="rounded-xs outline-none focus-visible:outline-solid focus-visible:outline-2 focus-visible:outline-ring">{title}</b> {rest}</>;
  if (bad) return <Note tone="warn">{said}</Note>;
  return <div className="flex gap-2.5 rounded-md bg-selected px-3 py-2.5"><CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0" /><span className="min-w-0 wrap-anywhere">{said}</span></div>;
}

interface FootProps extends UploadProps {
  counts: Counts;
  full: boolean;
  focus: (...names: string[]) => void;
  onAsk: () => void;
}

function startLabel(ready: number, form?: boolean): string {
  if (form) return ready ? `Send with ${plural(ready, "file")}` : "Send without files";
  return ready ? `Upload ${plural(ready, "file")}` : "Nothing to upload";
}

/** What to press before it runs. In a sheet, the button that acts stands last. */
function StartActions({ upload, counts, full, form, focus, onSendWithout, onCancel }: FootProps) {
  const ready = counts.ready.length;
  const cancel = onCancel && <Button type="button" variant="outline" onClick={onCancel}>Cancel</Button>;
  if (!counts.files && !form) return cancel;
  const start = () => {
    if (!ready) {
      onSendWithout?.();
      return;
    }
    focus("stop", "result");
    upload.run.start();
  };
  const clear = () => {
    focus("choose");
    const back = upload.run.clear();
    toast({ text: `${plural(counts.files, "file")} removed`, undo: back });
  };
  const send = <Button type="button" data-focus="start" disabled={full || (!form && !ready)} onClick={start}>{startLabel(ready, form)}</Button>;
  const amount = <span className="text-muted-foreground">{formatBytes(sizeOf(counts.ready))}{counts.out > 0 && `. ${count(counts.out)} skipped`}</span>;
  const none = <Button type="button" variant="ghost" onClick={clear}>Remove all</Button>;
  if (cancel) return <><span className="mr-auto flex items-center gap-x-1 max-md:*:last:hidden">{none}{amount}</span>{cancel}{send}</>;
  return <>{send}{counts.files > 0 && <>{none}{amount}</>}</>;
}

function againLabel({ short, failed }: Counts): string {
  if (short === 1) return failed ? "Try again" : "Upload";
  return failed ? `Try all ${count(short)} again` : `Upload all ${count(short)}`;
}

/** What to press once it has run. */
function EndActions({ upload, counts, form, focus, doneLabel = "Close", onDone }: FootProps) {
  const { short, done } = counts;
  const again = () => {
    focus("stop", "result");
    upload.run.retry();
  };
  const close = form ? `Send without ${short === 1 ? "it" : "them"}` : done ? doneLabel : "Close";
  return (
    <>
      {(short > 1 || (short > 0 && form)) && <Button type="button" onClick={again}>{againLabel(counts)}</Button>}
      <Button type="button" variant={short ? "outline" : "default"} onClick={() => onDone(upload.shown.files)}>{close}</Button>
    </>
  );
}

function Foot(props: FootProps) {
  const { upload, counts, onAsk } = props;
  const { running, ended } = upload.shown;
  if (running) return <Button type="button" variant="outline" data-focus="stop" onClick={onAsk}>Cancel</Button>;
  return ended && !counts.ready.length ? <EndActions {...props} /> : <StartActions {...props} />;
}

/** The cursor goes to what came of it, unless the reader is somewhere else by then. */
function useEndCursor(ended: boolean, box: React.RefObject<HTMLElement | null>, foot?: HTMLElement | null) {
  React.useEffect(() => {
    if (!ended) return;
    const at = document.activeElement;
    if (at && at !== document.body && !box.current?.contains(at) && !foot?.contains(at)) return;
    box.current?.querySelector<HTMLElement>('[data-focus="result"]')?.focus();
  }, [ended, box, foot]);
}

interface InsideProps {
  upload: Uploading;
  counts: Counts;
  words: UploadWords;
  area: UploadAreaProps;
  heading: "h3" | "h4";
  focus: (...names: string[]) => void;
}

/** The files that are chosen, and a small place to add more while more fit. */
function Inside({ upload, counts, words, area, heading, focus }: InsideProps) {
  const { shown, rules, run } = upload;
  const settled = shown.ended && !counts.ready.length && !counts.short;
  if (!counts.files) return <UploadArea {...area} />;
  return (
    <>
      {shown.ended && <Ended files={shown.files} words={words} />}
      {shown.running && <UploadProgress files={shown.files} />}
      <UploadList rules={rules} run={run} shown={shown} words={words} focus={focus} heading={heading} />
      {!settled && counts.taken < rules.maxCount && <UploadArea {...area} small />}
    </>
  );
}

/** A place to add files: what may be added, what stands in the way of each, and how far each is. */
export function Upload(props: UploadProps) {
  const { upload, title, folders, camera, over, form, versions, plain, foot, className } = props;
  const { shown, rules, run } = upload;
  const box = React.useRef<HTMLElement>(null);
  const focus = useFocusAfter(box, foot);
  const [asking, setAsking] = React.useState(false);
  const counts = counted(shown.files);
  const { need, full } = roomFor(shown.files, rules);
  useEndCursor(shown.ended, box, foot);
  const add = (files: Parameters<typeof run.add>[0]) => {
    focus(...(shown.running ? ["stop"] : ["start", "choose"]));
    run.add(files);
  };
  const words = { form, versions };
  const own = useFileDrop(add, over !== undefined);
  const area = { rules, onFiles: add, folders, camera, over: over || own.over };
  const actions = <Foot {...props} counts={counts} full={full} focus={focus} onAsk={() => setAsking(true)} />;
  return (
    <section ref={box} {...own.drop} role="group" aria-label={title ?? "Add files"} className={cn("grid grid-cols-[minmax(0,1fr)] gap-3", !plain && "rounded-lg border bg-card p-3.5", className)}>
      {title && <h3 className="font-semibold">{title}</h3>}
      <Notices upload={upload} full={full} need={need} />
      <Inside upload={upload} counts={counts} words={words} area={area} heading={title ? "h4" : "h3"} focus={focus} />
      {foot === undefined ? <div className="flex flex-wrap items-center gap-2 empty:hidden">{actions}</div> : foot && createPortal(actions, foot)}
      <StopQuestion open={asking} onOpenChange={setAsking} counts={counts} form={form} onStop={() => { focus("result"); run.stopAll(); }} />
    </section>
  );
}
