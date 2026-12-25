import { useState } from "react";
import { FileArchive, FolderInput, Tag } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";

import { dropFolder, makeFolder, type LibraryScope } from "@/api/portal/hooks/fileActions";
import { againFiles } from "@/api/portal/hooks/resourceList";
import { Button } from "@/components/ui/button";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { Upload } from "@/components/ui/upload";
import { UploadProgress } from "@/components/ui/upload-list";
import { firstOf } from "@/lib/peopleWords";
import { isShort, pathOf, willGo, type UploadFile } from "@/lib/upload";
import type { Uploading } from "@/lib/uploadRun";
import { plural } from "@/lib/values";
import { useTagSource } from "@/pages/assets/parts/tagSource";
import { useSending } from "@/lib/useSending";
import { expandArchives, isZip } from "../bulk/collect";
import { FormSheet, IncludeField, SEARCH_CHOICES } from "./FileForms";
import { libraryName } from "./libraries";
import { goesTo, PlaceFields, type Chosen } from "./PlaceFields";
import { nameOf, type FilePlace } from "./place";
import { endJob, hasForAll, setJob, useJob, type ForAll, type Into } from "./uploading";

interface Props {
  upload: Uploading;
  scope: (library: string) => LibraryScope;
  /** Only into this library, such as a project's. */
  only?: string;
  /** The library that is looked at, to start from. */
  library: string;
  /** Shows the folder that the files went to. */
  onShow: (place: FilePlace) => void;
  /** Files that are to be shared now that they are there. */
  onShare: (files: { id: string; name: string }[]) => void;
}

/** The upload that is open, if one is: which folder first, then the files. */
export function UploadSheet(props: Props) {
  const { open, into } = useJob();
  const [again, setAgain] = useState(false);
  if (!open) return null;
  if (!into || again) return <IntoSheet {...props} now={into} onClose={() => (into ? setAgain(false) : endJob())} onChosen={() => setAgain(false)} />;
  return <Files {...props} into={into} onAnother={() => setAgain(true)} />;
}

const START = /^(mine|global|persona|project)/;

/** Which folder the files go to, or a new one. */
function IntoSheet({ upload, scope, only, library, now, onClose, onChosen }: Props & { now: Into | null; onClose: () => void; onChosen: () => void }) {
  const [to, setTo] = useState<Chosen>(now ? { library: now.library, path: now.path } : { library: only ?? (START.test(library) ? library : "mine"), path: null });
  const state = useSending("The folder was not created");
  const ready = upload.shown.files.filter(willGo).length;
  const place = goesTo(to);
  const send = async () => { if (to.made) await makeFolder(scope(to.library), place!.path); };
  const done = () => {
    setJob({ into: { ...place!, scope: scope(to.library), name: nameOf(place!.path) || libraryName(to.library), made: Boolean(to.made) } });
    onChosen();
  };
  return (
    <FormSheet title={ready ? `Upload ${plural(ready, "file")} into which folder?` : "Upload into which folder?"} act="Go on" doing="Creating the folder…" state={state} dirty={ready > 0} onClose={onClose} onSubmit={() => { if (place) state.run(send, { onDone: done }); }}>
      <PlaceFields value={to} onChange={setTo} library={only} people />
    </FormSheet>
  );
}

const forAllSaid = ({ tags, description }: ForAll) => [firstOf(tags), description && `“${description.slice(0, 40)}${description.length > 40 ? "…" : ""}”`].filter(Boolean).join(". ") || "Search is set";

/** Tags, a description and the reach of search for every file of the upload. */
function ForAllSheet({ all, onClose }: { all: ForAll; onClose: () => void }) {
  const [now, setNow] = useState(all);
  const source = useTagSource();
  const set = (part: Partial<ForAll>) => setNow({ ...now, ...part });
  const use = () => {
    setJob({ all: { ...now, description: now.description.trim() } });
    onClose();
  };
  return (
    <FormSheet title="For all files in this upload" act="Use for all" doing="" state={{ busy: false, failure: "" }} dirty={JSON.stringify(now) !== JSON.stringify(all)} onClose={onClose} onSubmit={use}>
      <PickManyField label="Tags" help="Choose an existing tag or type a new one." max={20} source={source} value={now.tags} onChange={(tags) => set({ tags })} />
      <TextAreaField label="Description" help="Applied to every new file in this upload. New versions of existing files keep their current description." max={2000} rows={3} value={now.description} onChange={(description) => set({ description })} />
      <IncludeField value={now.index} onChange={(index) => set({ index })} options={[{ value: "", label: "As set for this kind of file" }, ...SEARCH_CHOICES]} />
    </FormSheet>
  );
}

/** A ZIP file goes as it is, or as the files in it. */
function Unpack({ upload, zips }: { upload: Uploading; zips: UploadFile[] }) {
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState("");
  const unpack = async () => {
    setBusy(true);
    setFailed("");
    const out = await expandArchives(zips.map((z) => ({ file: z.file!, relPath: pathOf(z) })), true);
    const bad = out.find((f) => f.problem);
    setBusy(false);
    if (bad) return setFailed(bad.problem!);
    zips.forEach((z) => upload.run.remove(z.id));
    upload.run.add(out.map(({ file, relPath }) => ({ name: file.name, size: file.size, path: relPath, file })));
  };
  return (
    <div className="grid justify-items-start gap-2">
      <Button type="button" variant="outline" busy={busy && "Unpacking…"} onClick={() => void unpack()}><FileArchive />{zips.length === 1 ? `Unpack “${zips[0]!.name}”` : `Unpack ${plural(zips.length, "ZIP file")}`}</Button>
      {failed && <Note tone="error">{failed}</Note>}
    </div>
  );
}

const isReadyZip = (f: UploadFile) => f.state === "ready" && f.file !== undefined && isZip(f.file);

/** What closing the window does, and what comes after the last file. */
function useEnd({ upload, onShow, onShare }: Pick<Props, "upload" | "onShow" | "onShare">, into: Into) {
  const qc = useQueryClient();
  const { share, sent } = useJob();
  const { files, running } = upload.shown;
  const arrived = files.some((f) => f.state === "done");
  const leave = () => {
    // It goes on by itself, or waits for an answer.
    if (running || files.some(isShort)) return setJob({ open: false });
    if (into.made && !arrived) void dropFolder(into.scope, into.path).then(() => againFiles(qc), () => {});
    endJob();
  };
  const done = () => {
    if (files.some(isShort) || !arrived) return leave();
    endJob();
    if (share && sent.length) onShare(sent);
    else onShow(into);
  };
  return { leave, done };
}

/** What else can be set before it starts. */
function Extras({ upload, ready, onSet }: { upload: Uploading; ready: number; onSet: () => void }) {
  const { all } = useJob();
  const zips = upload.shown.files.filter(isReadyZip);
  const set = hasForAll(all);
  return (
    <>
      {zips.length > 0 && <Unpack upload={upload} zips={zips} />}
      {ready > 0 && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <Button type="button" variant="outline" onClick={onSet}><Tag />{set ? "Change tags and description" : "Add tags and a description to all"}</Button>
          <span className="text-muted-foreground">{set ? forAllSaid(all) : "Files without a description show only their name."}</span>
        </div>
      )}
    </>
  );
}

function Files({ upload, into, onAnother, ...then }: Props & { into: Into; onAnother: () => void }) {
  const { all, share } = useJob();
  const [setting, setSetting] = useState(false);
  const { files, running, ended } = upload.shown;
  const ready = files.filter(willGo).length;
  const untouched = !running && !ended;
  const { leave, done } = useEnd({ upload, ...then }, into);
  if (setting) return <ForAllSheet all={all} onClose={() => setSetting(false)} />;
  return (
    <Sheet
      open
      onClose={leave}
      title={`Upload to “${into.name}”`}
      about={running && "You can close this window. The upload continues, and a message appears when it is done."}
      dirty={untouched && ready > 0}
      question={{ title: "Leave without uploading?", text: `${plural(ready, "file is", "files are")} chosen and not uploaded.`, leave: "Leave", stay: "Go on" }}
    >
      {untouched && <div><Button type="button" variant="outline" onClick={onAnother}><FolderInput />Another folder…</Button></div>}
      <Upload upload={upload} folders camera versions plain doneLabel={share ? "Share them…" : "Show them"} onDone={done} />
      {!running && <Extras upload={upload} ready={ready} onSet={() => setSetting(true)} />}
    </Sheet>
  );
}

/** What the upload does while its window is closed, and what it left behind. */
export function UploadNote({ upload }: { upload: Uploading }) {
  const { open, into } = useJob();
  const { files, running } = upload.shown;
  const short = files.filter(isShort);
  if (open || !into) return null;
  const show = (word: string) => <Button type="button" variant="outline" onClick={() => setJob({ open: true })}>{word}</Button>;
  if (running) return <div className="flex flex-wrap items-center gap-3 rounded-lg border bg-card p-3"><div className="min-w-0 flex-1 basis-60"><UploadProgress files={files} /></div>{show("Show the upload")}</div>;
  if (short.length === 0) return null;
  return (
    <Note tone="warn" title={`${plural(short.length, "file was", "files were")} not uploaded to “${into.name}”`}>
      {firstOf(short.map((f) => f.name))}
      <div className="flex flex-wrap gap-2 pt-1">{show("Review and retry")}<Button type="button" variant="ghost" onClick={endJob}>Dismiss</Button></div>
    </Note>
  );
}
