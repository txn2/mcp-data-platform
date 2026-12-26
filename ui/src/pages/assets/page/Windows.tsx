import { useRestoreVersion } from "@/api/portal/hooks/assetPage";
import { toastWithUndo } from "@/api/changes";
import { ShareDialog } from "@/components/ShareDialog";
import { GoBackQuestion } from "@/components/ui/versions";
import { VersionCompareDialog } from "@/components/VersionCompareDialog";
import type { ComparePair } from "@/lib/documentVersions";
import { AssetWindow } from "../list/AssetWindows";
import type { Navigate } from "../parts/AssetsFrame";
import { AssetForm } from "./Forms";
import type { AssetDoingHere } from "./Head";
import { asRow, type AssetThing } from "./thing";

/** What is open over the page. */
export interface Open {
  doing?: AssetDoingHere;
  /** Two versions beside each other. */
  pair?: ComparePair;
  /** The version somebody wants to go back to. */
  back?: number;
}

interface Props {
  open: Open;
  thing: AssetThing;
  onClose: () => void;
  /** The asset is in Trash now. */
  onGone: () => void;
  /** An earlier version is the current one again. */
  onBack: () => void;
  onNavigate: Navigate;
}

/** The window that is open over the page of an asset. */
export function Windows({ open: { doing, pair, back }, ...props }: Props) {
  if (doing) return <Doing {...props} doing={doing} />;
  if (pair) return <Compared {...props} pair={pair} />;
  return back === undefined ? null : <GoBack {...props} to={back} />;
}

type Part = Omit<Props, "open">;

function Doing({ doing, thing, onClose, onGone, onNavigate }: Part & { doing: AssetDoingHere }) {
  const { id, asset, admin } = thing;
  switch (doing) {
    case "share": return <ShareDialog open target={{ type: "asset", id, name: asset.name, ownerEmail: asset.owner_email }} onOpenChange={(open) => { if (!open) onClose(); }} />;
    case "collection":
    case "project":
    case "trash": {
      const done = (applied: string[]) => {
        onClose();
        if (doing === "trash" && applied.length) onGone();
      };
      return <AssetWindow doing={{ what: doing, items: [asRow(thing)] }} admin={admin} onClose={onClose} onDone={(_, applied) => done(applied)} onNavigate={onNavigate} />;
    }
    default: return <AssetForm what={doing} thing={thing} onClose={onClose} onNavigate={onNavigate} />;
  }
}

function Compared({ pair, thing: { id, asset, versions }, onClose }: Part & { pair: ComparePair }) {
  if (!versions) return null;
  return <VersionCompareDialog file={{ kind: "asset", id, name: asset.name }} contentType={asset.content_type} versions={versions} currentVersion={asset.current_version} pair={pair} onClose={onClose} />;
}

function GoBack({ to, thing: { id, asset, versions, pinned }, onClose, onBack }: Part & { to: number }) {
  const restore = useRestoreVersion(id);
  const version = versions?.find((v) => v.version === to);
  if (!version) return null;
  const done = () => {
    onClose();
    onBack();
    toastWithUndo(`Version ${to} is current again`, () => restore.mutateAsync(asset.current_version), () => {});
  };
  return <GoBackQuestion version={version} next={asset.current_version + 1} published={pinned} goBack={{ run: async (v) => { await restore.mutateAsync(v); } }} onClose={onClose} onDone={done} />;
}
