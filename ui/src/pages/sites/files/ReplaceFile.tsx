import { useState } from "react";

import { useSiteDone } from "@/api/sites/base";
import { useUploadFiles } from "@/api/sites/files";
import { useSiteLimits } from "@/api/sites/siteList";
import { UploadField } from "@/components/ui/upload-field";
import { endingOf } from "@/lib/file";
import { formatBytes } from "@/lib/format";
import type { Picked } from "@/lib/upload";
import { sayCount } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import { quoted } from "../words";
import type { FileDialogProps } from "./FileDialogs";
import { baseOf, folderOf } from "./kinds";
import { NoteField } from "./NoteField";
import { useOnTop } from "./useOnTop";

/** Another file of the same kind under the same name, so that the pages that use it still find it. */
export function ReplaceFile({ site, asked, onClose }: FileDialogProps) {
  const [file, setFile] = useState<Picked | null>(null);
  const [note, setNote] = useState("");
  const upload = useUploadFiles(site.name);
  const top = useOnTop(site);
  const done = useSiteDone(site.name);
  const maxSize = useSiteLimits().data?.limits.max_file_bytes ?? Infinity;
  const name = baseOf(asked.path);
  const ending = endingOf(name);
  const refuse = (f: Picked) => (endingOf(f.name) === ending ? "" : `This is ${endingOf(f.name) ? `a .${endingOf(f.name)} file` : "a different file type"}, but pages use the name ${quoted(name)}`);
  const send = () => upload.mutate({ files: [new File([file!.file!], name, { type: file!.file!.type })], folder: folderOf(asked.path), base: top.base, note: note.trim() || `Replaced ${asked.path}`.slice(0, 200) }, {
    onError: top.onError,
    onSuccess: (r) => {
      done(`${quoted(name)} replaced. dev now has release ${sayCount(r.release?.number ?? top.base + 1)}`, r.undo);
      onClose();
    },
  });
  return (
    <FormSheet title={`Replace ${quoted(name)}`} about={<span className="wrap-anywhere">{asked.path}</span>} act="Replace file" acting="Uploading…" fault="The file could not be replaced" dirty={file !== null || note !== ""} busy={upload.isPending} error={!top.clashed && upload.error} note={top.note} onSubmit={send} onClose={onClose}>
      <UploadField label="File" required value={file} onChange={setFile} rules={{ maxSize, refuse }} help={`${ending ? `A .${ending} file. ` : ""}${asked.size ? `Current size: ${formatBytes(asked.size)}.` : ""}`} />
      {file && file.name !== name && !refuse(file) && <p className="text-muted-foreground wrap-anywhere">The name {quoted(name)} on the site does not change.</p>}
      <NoteField value={note} onChange={setNote} />
    </FormSheet>
  );
}
