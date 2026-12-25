import { toastWithUndo } from "@/api/changes";
import { useRestoreFile } from "@/api/portal/hooks/filePage";
import { MakeTableSheet } from "@/components/tables/MakeTableSheet";
import { VersionCompareDialog } from "@/components/VersionCompareDialog";
import { GoBackQuestion } from "@/components/ui/versions";
import type { ComparePair } from "@/lib/documentVersions";
import type { Navigate } from "@/pages/assets/parts/AssetsFrame";
import { FileWindow } from "../files/FileWindow";
import { fileItem } from "../files/items";
import type { FileDoingHere } from "./Head";
import { KindSheet } from "./KindSheet";
import { asFileRow, type FileThing } from "./thing";

/** What is open over the page. */
export interface Open {
  doing?: FileDoingHere;
  /** Two versions beside each other. */
  pair?: ComparePair;
  /** The version somebody wants to go back to. */
  back?: number;
}

interface Props {
  open: Open;
  thing: FileThing;
  onClose: () => void;
  /** The file is in Trash now. */
  onGone: () => void;
  /** The current version is another one now. */
  onCurrent: () => void;
  onNavigate: Navigate;
}

/** The window that is open over the page of a file. */
export function Windows({ open: { doing, pair, back }, ...props }: Props) {
  if (doing) return <Doing {...props} doing={doing} />;
  if (pair) return <Compared {...props} pair={pair} />;
  return back === undefined ? null : <GoBack {...props} to={back} />;
}

type Part = Omit<Props, "open">;

function Doing({ doing, thing, onClose, onGone, onCurrent, onNavigate }: Part & { doing: FileDoingHere }) {
  const { id, file, place, where } = thing;
  if (doing === "kind") return <KindSheet file={file} onClose={onClose} />;
  if (doing === "table") return <MakeTableSheet kind="resource" id={id} name={file.display_name} noun="file" onClose={onClose} />;
  const done = (applied: string[]) => {
    onClose();
    if (applied.length === 0) return;
    if (doing === "trash") onGone();
    if (doing === "version") onCurrent();
  };
  const items = [fileItem(asFileRow(thing))];
  return <FileWindow doing={{ what: doing, items }} place={place} from={{ library: place.library, path: place.path, scope: where.scope }} mine={where.mine} scope={where.scope} onClose={onClose} onDone={done} onNavigate={onNavigate} />;
}

function Compared({ pair, thing: { id, file, versions, current }, onClose }: Part & { pair: ComparePair }) {
  if (!versions || current === undefined) return null;
  return <VersionCompareDialog file={{ kind: "resource", id, name: file.filename }} contentType={file.mime_type} versions={versions} currentVersion={current} pair={pair} onClose={onClose} />;
}

function GoBack({ to, thing: { id, versions, current }, onClose, onCurrent }: Part & { to: number }) {
  const restore = useRestoreFile(id);
  const version = versions?.find((v) => v.version === to);
  if (!version || current === undefined) return null;
  const done = () => {
    onClose();
    onCurrent();
    toastWithUndo(`Version ${to} is current again`, () => restore.mutateAsync(current), () => {});
  };
  return <GoBackQuestion version={version} next={current + 1} goBack={{ run: async (v) => { await restore.mutateAsync(v); } }} onClose={onClose} onDone={done} />;
}
