import { useState } from "react";

import { useSiteDone } from "@/api/sites/base";
import { useFileUses, useMoveFile } from "@/api/sites/files";
import { CheckField } from "@/components/ui/choice-field";
import { TextField } from "@/components/ui/text-field";
import { endingOf } from "@/lib/file";
import { plural } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import { quoted } from "../words";
import type { FileDialogProps } from "./FileDialogs";
import { baseOf, folderOf, isPageFile, nameProblem } from "./kinds";
import { SiteFolderField } from "./SiteFolderField";
import { useOnTop } from "./useOnTop";

/** A new name or folder. The links in other files are changed with it. */
export function MoveFile({ site, asked, onClose, onFolder, onGone }: FileDialogProps) {
  const from = asked.path;
  const ending = endingOf(from);
  const page = isPageFile(from);
  const [folder, setFolder] = useState<string | null>(folderOf(from));
  const [name, setName] = useState(baseOf(from));
  const [redirect, setRedirect] = useState(page);
  const move = useMoveFile(site.name);
  const top = useOnTop(site);
  const done = useSiteDone(site.name);
  const uses = useFileUses(site.name, from).data?.total ?? 0;
  const whole = (n: string) => `${folder ?? ""}${ending && !endingOf(n) ? `${n.trim()}.${ending}` : n.trim()}`;
  const to = whole(name);
  const check = () => {
    if (to === from) return "This is the current name and folder.";
    return ending && endingOf(to) !== ending ? `Keep .${ending} at the end of the name.` : nameProblem(to);
  };
  const send = () => move.mutate({ from, to, base: top.base, redirect: page && redirect, note: `Renamed ${from} to ${to}`.slice(0, 1000) }, {
    onError: top.onError,
    onSuccess: (r) => {
      done(`${quoted(baseOf(from))} renamed to ${quoted(to)}`, r.undo);
      onClose();
      if (onGone) onGone(to);
      else onFolder(folderOf(to));
    },
  });
  return (
    <FormSheet title={`Rename or move ${quoted(baseOf(from))}`} act="Save" acting="Saving…" fault="The file could not be renamed or moved" dirty={to !== from} busy={move.isPending} error={!top.clashed && move.error} note={top.note} onSubmit={send} onClose={onClose}>
      <SiteFolderField site={site.name} value={folder} onChange={setFolder} />
      <TextField label="Name" required max={200} missing="Enter a name." value={name} onChange={setName} check={check} />
      {page && <CheckField label="Redirect the old address" help="Links to the old address will continue to work." value={redirect} onChange={setRedirect} />}
      {uses > 0 && <p>{plural(uses, "page uses", "pages use")} this file. Their links will be updated.</p>}
    </FormSheet>
  );
}
