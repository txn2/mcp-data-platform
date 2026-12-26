import { useState } from "react";

import { useSiteDone } from "@/api/sites/base";
import { useFileUses, useRemoveFile, type FileUses } from "@/api/sites/files";
import { Loading, NotLoaded } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import { quoted } from "../words";
import type { FileDialogProps } from "./FileDialogs";
import { baseOf, folderOf, isPageFile } from "./kinds";
import { NoteField } from "./NoteField";
import { useOnTop } from "./useOnTop";

const FIRST = 5;

/** What visitors would miss, before a file or a folder is deleted. */
export function DeleteFile({ site, asked, onClose, onFolder, onGone }: FileDialogProps) {
  const { path } = asked;
  const folder = path.endsWith("/");
  const words = folder ? { title: "Delete folder", act: "Delete folder", kept: "the files" } : { title: "Delete", act: "Delete file", kept: "the file" };
  const [note, setNote] = useState("");
  const remove = useRemoveFile(site.name);
  const top = useOnTop(site);
  const done = useSiteDone(site.name);
  const uses = useFileUses(site.name, path);
  const name = quoted(folder ? path.slice(0, -1) : baseOf(path));
  const send = () => remove.mutate({ path, base: top.base, note: note.trim() || `Deleted ${path}`.slice(0, 1000) }, {
    onError: top.onError,
    onSuccess: (r) => {
      done(`${name} deleted`, r.undo);
      onClose();
      if (onGone) onGone(null);
      else onFolder(folderOf(path));
    },
  });
  return (
    <FormSheet title={`${words.title} ${name}?`} act={words.act} acting="Deleting…" fault="The files could not be deleted" danger dirty={note !== ""} busy={remove.isPending} error={!top.clashed && remove.error} note={top.note} onSubmit={send} onClose={onClose}>
      {folder && <p>The folder has {plural(asked.files ?? 0, "file")}. All of them will be deleted.</p>}
      {uses.isLoading && <Loading label="Checking which pages use it"><p className="text-muted-foreground">Checking which pages use it…</p></Loading>}
      {uses.isError && <NotLoaded small what="The list of affected pages" onRetry={() => void uses.refetch()} />}
      {uses.data && <Uses uses={uses.data} folder={folder} page={isPageFile(path)} />}
      <p>This creates release {sayCount(top.base + 1)} in dev. Earlier releases still have {words.kept}.</p>
      <NoteField value={note} onChange={setNote} />
    </FormSheet>
  );
}

function Uses({ uses: { pages, total }, folder, page }: { uses: FileUses; folder: boolean; page: boolean }) {
  return (
    <>
      {page && <p>Visitors to its address will see “Not found”.</p>}
      {total === 0 && !page && <p>No {folder ? "other page uses these files" : "page uses this file"}.</p>}
      {total > 0 && (
        <div>
          <b>{folder ? plural(total, "other page uses", "other pages use") : plural(total, "page uses", "pages use")} {folder ? "files in this folder" : "this file"}.</b> {total === 1 ? "It" : "They"} will be incomplete or show an error.
          <p className="text-muted-foreground wrap-anywhere">{pages.slice(0, FIRST).map((p) => p.path).join(", ")}{total > FIRST && ` and ${sayCount(total - Math.min(FIRST, pages.length))} more`}</p>
        </div>
      )}
    </>
  );
}
