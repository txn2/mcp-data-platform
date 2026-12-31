import { useQueryClient } from "@tanstack/react-query";

import { MOST } from "@/api/portal/hooks/fileActions";
import { againFiles, changeFiles, takeBackFiles, type FileBulk } from "@/api/portal/hooks/resourceList";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { ShareDialog } from "@/components/ShareDialog";
import { useChangeMany, type Partly } from "@/pages/assets/list/partly";
import { ShareManySheet } from "@/pages/assets/parts/ShareManySheet";
import type { Navigate } from "@/pages/assets/parts/AssetsFrame";
import { NewVersionSheet } from "../file/NewVersionSheet";
import type { ZipFrom } from "./downloads";
import { EditFileSheet } from "./EditFileSheet";
import { AddTagsSheet, EditFolderSheet, RemoveTagsSheet, type FormProps } from "./FileForms";
import { DownloadLinkSheet, TooMany, TrashItems, TrashOneFile, WhoMayChangeSheet } from "./FileWindows";
import { filesOf, reached, type FileItem, type FolderItem, type Kept } from "./items";
import { MoveSheet } from "./MoveSheet";
import type { FilePlace } from "./place";

/** The window that is open over a list of files, and what it is about. */
export interface FileDoing {
  what: "edit" | "move" | "tags" | "untag" | "share" | "project" | "link" | "rights" | "version" | "trash";
  items: Kept[];
  /** They were dropped on this folder. */
  onto?: FilePlace;
}

interface Props extends Pick<FormProps, "mine" | "scope" | "onDone"> {
  doing: FileDoing;
  place: FilePlace;
  from: ZipFrom;
  only?: string;
  onClose: () => void;
  onNavigate: Navigate;
}

/** What each change is called where it would reach too many files. */
const AT_ONCE: Partial<Record<FileDoing["what"], string>> = { move: "move", tags: "tag", trash: "delete" };

export function FileWindow(props: Props) {
  const { doing: { what, items }, mine, scope, onClose, onDone } = props;
  const form: FormProps = { items, mine, scope, onClose, onDone };
  const verb = AT_ONCE[what];
  // A folder moves in one piece, so only the files that were selected themselves count then.
  const many = what === "move" ? filesOf(items).length : reached(items);
  if (verb && many > MOST) return <TooMany items={items} does={verb} onClose={onClose} />;
  switch (what) {
    case "tags": return <AddTagsSheet {...form} />;
    case "untag": return <RemoveTagsSheet {...form} />;
    case "move": return <MoveSheet {...form} from={props.place} only={props.only} onto={props.doing.onto} />;
    case "link": return <DownloadLinkSheet items={items} from={props.from} onClose={onClose} />;
    case "project": return <AddToProjectDialog kind="resource" items={filesOf(items).map(({ id, name }) => ({ id, name }))} onClose={onClose} onNavigate={props.onNavigate} />;
    case "share": return <ShareFiles files={filesOf(items)} onClose={onClose} onDone={(applied, left) => onDone(applied, left && { ...left, reasons: left.reasons.map((r) => ({ ...r, items: items.filter((i) => r.items.some((x) => x.id === i.id)) })) })} />;
    default: return <OfOne {...props} form={form} />;
  }
}

/** What is done with one alone. */
function OfOne({ doing: { what, items }, form }: Props & { form: FormProps }) {
  const { scope, onClose, onDone } = form;
  const [item] = items as [Kept];
  const done = () => onDone([item.id], null);
  if (what === "rights") return <WhoMayChangeSheet item={item as FolderItem} onClose={onClose} />;
  if (what === "version") return <NewVersionSheet file={(item as FileItem).row} onClose={onClose} onDone={done} />;
  if (what === "edit") return item.kind === "folder" ? <EditFolderSheet item={item} scope={scope} onClose={onClose} onRenamed={done} /> : <EditFileSheet item={item} onClose={onClose} onDone={done} />;
  return items.length === 1 && item.kind === "file" ? <TrashOneFile file={item.row} onClose={onClose} onDone={done} /> : <TrashItems {...form} />;
}

const MAY_CHANGE = "Can also edit the file, its name, description and tags.";
type Shared = { id: string; name: string; /** Somebody else's: only who may move it can share it. */ may_move?: boolean };

/** Shares files: one with everybody who has it, several with the same people. */
export function ShareFiles({ files, onClose, onDone }: { files: Shared[]; onClose: () => void; onDone: (applied: string[], left: Partly<Shared> | null) => void }) {
  const qc = useQueryClient();
  const [one] = files as [Shared];
  const state = useChangeMany<Shared, FileBulk>(files, {
    nouns: ["file", "files"],
    after: () => againFiles(qc),
    onDone,
    send: async (ids, bulk) => {
      const done = await changeFiles(ids, bulk);
      return { ...done, undo: takeBackFiles(done, bulk) };
    },
  });
  if (files.length === 1) return <ShareDialog open target={{ type: "resource", id: one.id, name: one.name }} onOpenChange={(open) => { if (!open) onClose(); }} />;
  return (
    <ShareManySheet
      nouns={["file", "files"]}
      count={files.length}
      others={files.filter((f) => f.may_move === false).length}
      mayEdit={MAY_CHANGE}
      state={state}
      onClose={onClose}
      onShare={(shares, whom) => state.run({ action: "share", shares }, { done: (what) => `${what} shared with ${whom}`, did: "shared" })}
    />
  );
}
