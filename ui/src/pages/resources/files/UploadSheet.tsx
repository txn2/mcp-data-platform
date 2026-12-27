import { useState } from "react";
import { FileArchive, Folder, Tag } from "lucide-react";

import type { LibraryScope } from "@/api/portal/hooks/fileActions";
import { useLibraries } from "@/api/portal/hooks/resourceList";
import { Button } from "@/components/ui/button";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { Upload } from "@/components/ui/upload";
import { UploadProgress } from "@/components/ui/upload-list";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { firstOf } from "@/lib/peopleWords";
import { isShort, pathOf, willGo, type UploadFile } from "@/lib/upload";
import type { Uploading } from "@/lib/uploadRun";
import { plural } from "@/lib/values";
import { useTagSource } from "@/pages/assets/parts/tagSource";
import { expandArchives, isZip } from "../bulk/collect";
import { FormSheet, IncludeField, SEARCH_CHOICES } from "./FileForms";
import { libraryIcon, libraryName, sayPlace, whoOpensLibrary } from "./libraries";
import { PlaceList, usePlacesToAdd } from "./PlaceList";
import { nameOf, type FilePlace } from "./place";
import { endJob, hasForAll, setJob, useJob, type ForAll, type Into } from "./uploading";

interface Props {
  upload: Uploading;
  scope: (library: string) => LibraryScope;
  /** Only into this library, such as a project's. */
  only?: string;
}

/** The upload that is open, if one is. Where it goes is asked first only if it did not start in a place. */
export function UploadSheet(props: Props) {
  const { open, into } = useJob();
  const [again, setAgain] = useState(false);
  if (!open) return null;
  if (!into || again) return <PlaceSheet {...props} now={into} onClose={() => (into ? setAgain(false) : endJob())} onChosen={() => setAgain(false)} />;
  return <Files {...props} into={into} onAnother={() => setAgain(true)} />;
}

/** The place that is chosen: at first where the upload goes now, or the only one there is. */
function useChosen({ scope, only }: Pick<Props, "scope" | "only">, now: Into | null) {
  const within = useJob((j) => (now ? undefined : j.within));
  const part = { only: only ?? within, also: now ? { library: now.library, name: now.home } : undefined };
  const { single } = usePlacesToAdd(part);
  const libraries = useLibraries().data;
  const [chosen, setChosen] = useState<FilePlace | null>(now && { library: now.library, path: now.path });
  const to = chosen ?? single;
  const intoOf = (place: FilePlace): Into => {
    const at = place.library === now?.library ? now : { scope: scope(place.library), home: libraryName(place.library, libraries?.find((l) => l.library === place.library)?.name) };
    return { ...place, scope: at.scope, home: at.home, name: nameOf(place.path) || at.home };
  };
  return { part, to, setChosen, intoOf };
}

/** Which of the places the reader may add to. A folder is made in the list, not here. */
function PlaceSheet({ upload, now, onClose, onChosen, ...of }: Props & { now: Into | null; onClose: () => void; onChosen: () => void }) {
  const { part, to, setChosen, intoOf } = useChosen(of, now);
  const ready = upload.shown.files.filter(willGo).length;
  const use = () => {
    if (!to) return;
    setJob({ into: intoOf(to) });
    onChosen();
  };
  return (
    <Sheet
      open
      onClose={onClose}
      title={now ? "Change folder" : "Where do the files go?"}
      about={!now && ready > 0 && `${plural(ready, "file")} selected`}
      dirty={!now && ready > 0}
      question={CLOSE(ready)}
      onSubmit={use}
      footer={<><Button type="button" variant="outline" onClick={onClose}>{now ? "Back" : "Cancel"}</Button><Button type="submit" reason={to ? undefined : "Select a folder"}>{now ? "Use this folder" : "Continue"}</Button></>}
    >
      <PlaceList {...part} value={to} onChange={setChosen} />
    </Sheet>
  );
}

const CLOSE = (ready: number) => ({ title: "Close without uploading?", text: `${plural(ready, "file is", "files are")} selected but not uploaded.`, leave: "Close", stay: "Continue" });

const forAllSaid = ({ tags, description }: ForAll) => [firstOf(tags), description && `“${description.slice(0, 40)}${description.length > 40 ? "…" : ""}”`].filter(Boolean).join(". ") || "Search setting changed";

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
    <FormSheet title="Settings for all files" act="Apply to all" doing="" state={{ busy: false, failure: "" }} dirty={JSON.stringify(now) !== JSON.stringify(all)} onClose={onClose} onSubmit={use}>
      <PickManyField label="Tags" help="Select existing tags or enter new ones." max={20} source={source} value={now.tags} onChange={(tags) => set({ tags })} />
      <TextAreaField label="Description" help="Applied to every new file in this upload. New versions of existing files keep their current description." max={2000} rows={3} value={now.description} onChange={(description) => set({ description })} />
      <IncludeField value={now.index} onChange={(index) => set({ index })} options={[{ value: "", label: "Default for this file type" }, ...SEARCH_CHOICES]} />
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
          <Button type="button" variant="outline" onClick={onSet}><Tag />{set ? "Edit tags and description" : "Add tags and a description to all"}</Button>
          <span className="text-muted-foreground">{set ? forAllSaid(all) : "A description makes files easier to find."}</span>
        </div>
      )}
    </>
  );
}

/** Where the files go and who can open them there, with the way to another place. */
function Goes({ into, onAnother }: { into: Into; /** Left out once the upload has started. */ onAnother?: () => void }) {
  const { external } = usePortalAccess();
  const Icon = into.path ? Folder : libraryIcon(into.library);
  return (
    <div className="flex gap-2 text-muted-foreground">
      <Icon aria-hidden className="mt-0.5 size-4 shrink-0" />
      <div className="flex min-w-0 flex-wrap gap-x-2">
        <span className="min-w-0 wrap-anywhere">{sayPlace(into.library, into.path, into.home)}. {whoOpensLibrary(into.library, into.home, { outside: external })}</span>
        {onAnother && <Button type="button" variant="link" className="h-auto min-h-0 px-0 max-md:min-h-11" onClick={onAnother}>Change folder…</Button>}
      </div>
    </div>
  );
}

function Files({ upload, into, onAnother }: Props & { into: Into; onAnother: () => void }) {
  const { all } = useJob();
  const [setting, setSetting] = useState(false);
  const [foot, setFoot] = useState<HTMLElement | null>(null);
  const { files, running, ended } = upload.shown;
  const ready = files.filter(willGo).length;
  const untouched = !running && !ended;
  // It goes on by itself, or waits for an answer.
  const leave = () => (running || files.some(isShort) ? setJob({ open: false }) : endJob());
  if (setting) return <ForAllSheet all={all} onClose={() => setSetting(false)} />;
  return (
    <Sheet
      open
      onClose={leave}
      title={`Upload to “${into.name}”`}
      about={running && "You can close this window. The upload continues in the background."}
      dirty={untouched && ready > 0}
      question={CLOSE(ready)}
      footer={<div ref={setFoot} className="flex min-w-0 flex-1 flex-wrap items-center justify-end gap-2 max-md:*:flex-1" />}
    >
      <Goes into={into} onAnother={untouched ? onAnother : undefined} />
      <Upload upload={upload} folders camera versions plain foot={foot} onCancel={leave} onDone={leave} />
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
  if (running) return <div className="flex flex-wrap items-center gap-3 rounded-lg border bg-card p-3"><div className="min-w-0 flex-1 basis-60"><UploadProgress files={files} /></div>{show("Show upload")}</div>;
  if (short.length === 0) return null;
  return (
    <Note tone="warn" title={`${plural(short.length, "file was", "files were")} not uploaded to “${into.name}”`}>
      {firstOf(short.map((f) => f.name))}
      <div className="flex flex-wrap gap-2 pt-1">{show("Review and retry")}<Button type="button" variant="ghost" onClick={endJob}>Close</Button></div>
    </Note>
  );
}
