import { useState } from "react";
import { X } from "lucide-react";

import { useSiteDone } from "@/api/sites/base";
import { useFileFolder, useUploadFiles, type SiteFile } from "@/api/sites/files";
import { useSiteLimits } from "@/api/sites/siteList";
import { Button, IconButton } from "@/components/ui/button";
import { Field, useField } from "@/components/ui/field";
import { PickFiles, UploadArea, useFileDrop } from "@/components/ui/upload-area";
import { formatBytes } from "@/lib/format";
import type { Picked } from "@/lib/upload";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import type { FileDialogProps } from "./FileDialogs";
import { kindOf } from "./kinds";
import { NoteField } from "./NoteField";
import { SiteFolderField } from "./SiteFolderField";
import { useOnTop } from "./useOnTop";

/** What the server takes in one go. */
const MOST = 500;
const FIRST = 6;
/** Until the server has said what it allows. */
const USUAL_SIZE = 64 * 1024 * 1024;

const nameOf = (f: Picked) => f.path || f.name;

/** Why these cannot be sent, or "". */
export function listProblem(files: Picked[], maxSize: number): string {
  if (files.length === 0) return "Select at least one file.";
  if (files.length > MOST) return `You selected ${sayCount(files.length)} files. One upload can have up to ${MOST}. For more files, use “Publish files” in Environments.`;
  const large = files.filter((f) => f.size > maxSize).length;
  return large ? `${plural(large, "file is", "files are")} too large. Remove ${large === 1 ? "it" : "them"} from the list.` : "";
}

/** Adds files to a folder. One of the same name is replaced. */
export function UploadFiles({ site, asked, onClose, onFolder }: FileDialogProps) {
  const [folder, setFolder] = useState<string | null>(asked.path);
  const [files, setFiles] = useState<Picked[]>([]);
  const [note, setNote] = useState("");
  const upload = useUploadFiles(site.name);
  const top = useOnTop(site);
  const done = useSiteDone(site.name);
  const maxSize = useSiteLimits().data?.limits.max_file_bytes ?? USUAL_SIZE;
  const view = useFileFolder(site.name, folder ?? "", "name", 1, folder !== null).data;
  const there = (f: Picked) => view?.items.find((x) => x.path === `${folder}${nameOf(f)}`);
  const add = (picked: Picked[]) => setFiles((was) => [...was.filter((f) => !picked.some((p) => nameOf(p) === nameOf(f))), ...picked]);
  const send = () => {
    const replaced = files.filter(there).length;
    upload.mutate({ files: files.map((f) => new File([f.file!], nameOf(f), { type: f.file!.type })), folder: folder!, base: top.base, note: note.trim() }, {
      onError: top.onError,
      onSuccess: (r) => {
        done(`${plural(files.length, "file")} uploaded${replaced ? `, ${replaced === files.length ? "" : `${replaced} of them `}replaced` : ""}. dev now has release ${sayCount(r.release?.number ?? top.base + 1)}`, r.undo);
        onClose();
        onFolder(folder!);
      },
    });
  };
  return (
    <FormSheet title="Upload files" act={files.length ? `Upload ${plural(files.length, "file")}` : "Upload"} acting={`Uploading ${plural(files.length, "file")}…`} fault="The files could not be uploaded" dirty={files.length > 0 || note !== ""} busy={upload.isPending} error={!top.clashed && upload.error} note={top.note} onSubmit={send} onClose={onClose}>
      <SiteFolderField site={site.name} value={folder} onChange={setFolder} />
      <FilesField files={files} maxSize={maxSize} there={there} complete={view !== undefined && view.total <= view.items.length} onAdd={add} onRemove={(f) => setFiles((was) => was.filter((x) => x !== f))} />
      <NoteField value={note} onChange={setNote} />
    </FormSheet>
  );
}

function FilesField({ files, maxSize, there, complete, onAdd, onRemove }: { files: Picked[]; maxSize: number; there: (f: Picked) => SiteFile | undefined; /** Every file of the folder is known. */ complete: boolean; onAdd: (files: Picked[]) => void; onRemove: (file: Picked) => void }) {
  const [all, setAll] = useState(false);
  const { over, drop } = useFileDrop(onAdd);
  const { id, message, control } = useField({ label: "Files", required: true, blank: files.length === 0, missing: "Select at least one file.", check: () => listProblem(files, maxSize) });
  // What is too large is never behind "Show all".
  const ordered = [...files].sort((a, b) => Number(b.size > maxSize) - Number(a.size > maxSize));
  return (
    <Field label="Files" required id={id} message={message} group>
      <div {...drop} role="group" aria-labelledby={`${id}-label`} aria-describedby={control["aria-describedby"]} className="grid grid-cols-[minmax(0,1fr)] gap-2">
        {files.length === 0 ? <UploadArea rules={{ maxCount: MOST, maxSize }} onFiles={onAdd} over={over} /> : (
          <>
            <ul className="rounded-md border bg-card">
              {ordered.slice(0, all ? undefined : FIRST).map((f) => {
                const Icon = kindOf(f.name).icon;
                const old = there(f);
                return (
                  <li key={nameOf(f)} className="flex items-center gap-2.5 border-b px-3 py-1.5 last:border-b-0">
                    <Icon aria-hidden className="size-4.5 shrink-0 text-muted-foreground" />
                    <span className="min-w-0 flex-1"><span className="wrap-anywhere">{nameOf(f)}</span><span className="block text-muted-foreground">{formatBytes(f.size)}{f.size <= maxSize && (old ? `. Replaces the version from ${old.changed_at ? sayWhen(new Date(old.changed_at)) : "before"}` : complete && ". New")}</span>{f.size > maxSize && <span className="block text-destructive">Too large. A file can have up to {formatBytes(maxSize)}.</span>}</span>
                    <IconButton type="button" variant="ghost" label={`Remove ${nameOf(f)}`} onClick={() => onRemove(f)}><X aria-hidden /></IconButton>
                  </li>
                );
              })}
            </ul>
            <div className="flex flex-wrap gap-3">
              {files.length > FIRST && <Button type="button" variant="link" className="px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(files.length)}`}</Button>}
              <PickFiles many onFiles={onAdd}>Add more files</PickFiles>
            </div>
          </>
        )}
      </div>
    </Field>
  );
}
