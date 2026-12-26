import * as React from "react";
import { Ban, Check, ChevronDown, TriangleAlert, X } from "lucide-react";

import { formatBytes } from "@/lib/format";
import { canDraw } from "@/lib/file";
import { groupsOf, isMoving, isShort, pathOf, progressOf, sayFile, type Taken, type UploadFile, type UploadGroup, type UploadRules, type UploadWords } from "@/lib/upload";
import type { UploadRun, UploadShown } from "@/lib/uploadRun";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { Button, IconButton } from "./button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from "./dropdown-menu";
import { FileLine, FileList, FileName } from "./file";
import { ProgressBar } from "./job";

/** The picture of a file that is still on the person's computer. */
function useOwnPicture(file: UploadFile): string | undefined {
  const [src, setSrc] = React.useState<string>();
  const data = canDraw(file.name) ? file.file : undefined;
  React.useEffect(() => {
    if (!data) return;
    const url = URL.createObjectURL(data);
    setSrc(url);
    return () => URL.revokeObjectURL(url);
  }, [data]);
  return data && src;
}

export interface TakenWords {
  /** The one that is there stays in a history. */
  versions?: boolean;
}

/** What a taken name may become, and what happens to the file that is there. */
const takes = (versions?: boolean): Record<Taken, { label: string; hint: string }> => ({
  new: versions
    ? { label: "Upload as new version", hint: "The current file is kept in the version history" }
    : { label: "Replace", hint: "The current file is kept in the previous release" },
  both: { label: "Keep both", hint: "A number is added to the new file name" },
  skip: { label: "Skip", hint: "The file is not uploaded" },
});

function TakenMenu({ file, taken, versions, onChoose }: { file: UploadFile; taken: Taken[]; versions?: boolean; onChoose: (take: Taken) => void }) {
  const words = takes(versions);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="outline" className="min-w-0 flex-1 justify-between md:flex-none" aria-label={`Action for ${pathOf(file)}: ${words[file.take ?? "new"].label}`}>
          {words[file.take ?? "new"].label}<ChevronDown aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-68">
        <DropdownMenuRadioGroup value={file.take} onValueChange={(v) => onChoose(v as Taken)}>
          {taken.map((t) => (
            <DropdownMenuRadioItem key={t} value={t}>
              <span className="min-w-0 flex-1"><span className="block font-medium">{words[t].label}</span><span className="block text-xs text-muted-foreground">{words[t].hint}</span></span>
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** A second file of the same name cannot be a new version of the first. */
const canChoose = (f: UploadFile, taken: Taken[]) => f.state === "ready" && f.clash && (taken.includes("both") || (taken.includes("new") && !f.twice));

const TONES = { plain: "text-muted-foreground", bad: "text-destructive", ok: "text-ok" };

function Said({ file, words }: { file: UploadFile; words: UploadWords }) {
  const { text, tone } = sayFile(file, words);
  const bad = file.state === "refused" ? Ban : TriangleAlert;
  const Sign = { plain: null, bad, ok: Check }[tone];
  return (
    <span className={cn("flex max-w-full items-baseline gap-1.25", TONES[tone])}>
      {Sign && <Sign className="size-3.25 shrink-0 self-center" aria-hidden />}
      <span className="min-w-0 wrap-anywhere">{text}</span>
    </span>
  );
}

interface ListProps {
  rules: UploadRules;
  run: UploadRun;
  shown: UploadShown;
  words: UploadWords;
  /** Where the cursor goes after the next change. */
  focus: (...names: string[]) => void;
}

/** The line whose button the cursor was on goes away: the next one takes it. */
function neighbour(files: UploadFile[], id: string): string {
  const at = files.findIndex((f) => f.id === id);
  const next = files[at + 1] ?? files[at - 1];
  return next ? `off:${next.id}` : "choose";
}

function LineActions({ file, rules, run, shown, words, focus }: ListProps & { file: UploadFile }) {
  const { id, name } = file;
  const taken = rules.taken ?? [];
  const leave = (act: () => void) => () => {
    focus(neighbour(shown.files, id), "choose");
    act();
  };
  return (
    <>
      {canChoose(file, taken) && <TakenMenu file={file} taken={taken} versions={words.versions} onChoose={(t) => run.choose([id], t)} />}
      {isShort(file) && <Button type="button" variant="outline" onClick={() => { focus("stop"); run.retry(id); }}>{file.state === "stopped" ? "Upload" : "Try again"}</Button>}
      {isMoving(file) && <IconButton label={`Stop ${name}`} data-focus={`off:${id}`} onClick={leave(() => run.stop(id))}><X /></IconButton>}
      {!isMoving(file) && file.state !== "done" && <IconButton label={`Remove ${name}`} data-focus={`off:${id}`} onClick={leave(() => run.remove(id))}><X /></IconButton>}
    </>
  );
}

/** One file of the list, with how far it is and what it needs. */
export function UploadLine(props: ListProps & { file: UploadFile }) {
  const { file, words, rules } = props;
  const src = useOwnPicture(file);
  return (
    <FileLine
      name={file.name}
      src={src}
      title={<FileName name={pathOf(file)} className="font-medium" />}
      say={<Said file={file} words={words} />}
      below={file.state === "sending" && <ProgressBar className="mt-1" label={pathOf(file)} share={file.share * 100} />}
      wide={canChoose(file, rules.taken ?? [])}
      actions={file.state !== "done" && <LineActions {...props} />}
    />
  );
}

/** One answer for every name that is taken. */
function TakenForAll({ files, rules, run, words }: ListProps & { files: UploadFile[] }) {
  if (files.length < 2) return null;
  const say = takes(words.versions);
  return (
    <div className="flex flex-wrap items-center gap-2 py-1">
      <span>{files.length.toLocaleString("en-US")} files already exist.</span>
      {(rules.taken ?? []).map((t) => (
        <Button key={t} type="button" variant="outline" aria-pressed={files.every((f) => f.take === t)} className="aria-pressed:border-primary aria-pressed:bg-selected" onClick={() => run.choose(files.map((f) => f.id), t)}>
          {say[t].label} for all
        </Button>
      ))}
    </div>
  );
}

function Group({ group, heading: Heading, ...props }: ListProps & { group: UploadGroup; heading: "h3" | "h4" }) {
  const [all, setAll] = React.useState(false);
  const { files, title, first } = group;
  const box = React.useRef<HTMLDivElement>(null);
  const showAll = () => {
    setAll(true);
    box.current?.focus();
  };
  return (
    <div ref={box} tabIndex={-1} role="group" aria-label={title} className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-1 outline-none">
      <Heading className="text-xs font-semibold">{title} <span className="font-normal text-muted-foreground">{files.length.toLocaleString("en-US")}</span></Heading>
      {group.id === "open" && <TakenForAll {...props} files={files.filter((f) => f.state === "ready" && f.clash && !f.twice)} />}
      <FileList className="w-full">{(all ? files : files.slice(0, first)).map((f) => <UploadLine key={f.id} file={f} {...props} />)}</FileList>
      {files.length > first && !all && <Button type="button" variant="link" className="px-0 no-underline hover:underline" onClick={showAll}>Show all {files.length.toLocaleString("en-US")}</Button>}
    </div>
  );
}

/** The list: what needs a person first, then what moves, then the rest. Long parts are folded. */
export function UploadList({ heading, ...props }: ListProps & { heading: "h3" | "h4" }) {
  const groups = groupsOf(props.shown.files, { ...props.words, over: props.shown.ended });
  return groups.map((group) => <Group key={group.id} group={group} heading={heading} {...props} />);
}

/** How far all of it is, said aloud a few times and not for every file. */
export function UploadProgress({ files }: { files: UploadFile[] }) {
  const { done, of, bytes, ofBytes } = progressOf(files);
  const quarter = Math.max(1, Math.ceil(of / 4));
  const said = Math.floor(done / quarter) * quarter;
  return (
    <div>
      <span className="sr-only" role="status">{plural(said, "file")} of {of.toLocaleString("en-US")} uploaded</span>
      <b>{done.toLocaleString("en-US")} of {plural(of, "file")}</b> <span className="text-muted-foreground">{formatBytes(bytes)} of {formatBytes(ofBytes)}</span>
      <ProgressBar className="mt-1" label="All files" share={ofBytes ? (bytes / ofBytes) * 100 : (done / Math.max(1, of)) * 100} />
    </div>
  );
}
