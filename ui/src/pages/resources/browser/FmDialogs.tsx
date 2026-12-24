import { useEffect, useState } from "react";
import type { Folder, Resource } from "@/api/resources/types";
import { ShareDialog } from "@/components/ShareDialog";
import { BulkUploadModal } from "../modals/BulkUploadModal";
import { UploadModal } from "../modals/UploadModal";
import type { SourceFile } from "../bulk/plan";
import type { ResourceRoot } from "../scopes";
import { deleteMany, describeFolder, expandPicked, folderDescription, summarize, tagMany, type Picked } from "./actions";
import { DeleteDialog, DescribeDialog, MoveDialog, TagDialog } from "./ActionDialogs";
import { MoveFolderDialog } from "./MoveFolderDialog";
import { NewUploadLinkDialog, UploadLinksDialog } from "./LinkDialogs";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { PermissionsDialog } from "./PermissionsDialog";
import type { useActions } from "./useActions";

/** Which dialog the file manager has open, if any. */
export type FmDialog =
  | { kind: "move" | "tag" | "delete"; picked: Picked }
  // One folder, to this library or another; to is where a refused rename or drop was taking it (#3570).
  | { kind: "moveFolder"; folder: string; to?: string }
  | { kind: "upload" | "uploadMany"; folder: string; files?: SourceFile[]; root: ResourceRoot; share?: boolean }
  // The share dialog on a file just uploaded with "Upload and share" (#2258).
  | { kind: "share"; resourceId: string }
  | { kind: "describe"; folder: string }
  // Link the picked files to projects where they live, never copied (#2989).
  | { kind: "project"; files: { id: string; name: string }[] }
  // Who may write a Global folder, for an administrator (#2684).
  | { kind: "permissions"; folder: string }
  // An upload link for a service (#2844), and the caller's open links.
  | { kind: "newLink"; folder: string; root: ResourceRoot }
  | { kind: "links"; folder?: string; root?: ResourceRoot }
  | null;

/** The open dialog: an action over the selection, or an upload. */
export function FmDialogs({
  dialog,
  root,
  path,
  folders,
  admin,
  personaNames,
  actions,
  moveLibraries,
  canFile,
  onClose,
  onNavigate,
  onDone,
  onShare,
  onNewLink,
}: {
  dialog: FmDialog;
  root: ResourceRoot;
  path: string;
  folders: Folder[];
  admin: boolean;
  personaNames: string[];
  actions: ReturnType<typeof useActions>;
  /** The libraries a folder moves to, and whether the caller writes at a path of one. */
  moveLibraries: ResourceRoot[];
  canFile: (root: ResourceRoot, path: string) => boolean;
  onClose: () => void;
  onNavigate: (path: string) => void;
  /** A dialog that finished cleanly, with what the toast says about it. */
  onDone: (message?: string) => void;
  /** Opens the share dialog on a file "Upload and share" just uploaded. */
  onShare: (resourceId: string) => void;
  /** Opens New upload link from the links list, where the folder in view takes uploads. */
  onNewLink?: () => void;
}) {
  if (!dialog) return null;
  const alone = standaloneDialog(dialog, onClose, onNavigate, onNewLink);
  if (alone) return alone;
  const paths = folders.map((f) => f.path);
  switch (dialog.kind) {
    case "upload":
    case "uploadMany":
      return (
        <Uploading dialog={dialog} root={root} paths={paths} admin={admin} personaNames={personaNames} onClose={onClose} onShare={onShare} />
      );
    case "move":
      return (
        <MoveDialog
          root={root}
          folders={folders}
          from={path}
          picked={dialog.picked}
          onClose={onClose}
          onMove={async (to) => {
            const outcomes = await actions.move(dialog.picked, to);
            if (!outcomes.some((o) => o.error)) onDone();
            return outcomes;
          }}
        />
      );
    case "moveFolder":
      return (
        <MoveFolderDialog
          from={{ root, path: dialog.folder }}
          to={dialog.to}
          libraries={moveLibraries}
          canFile={canFile}
          onClose={onClose}
          onMove={async (to, confirm) => {
            await actions.moveFolder(dialog.folder, to, confirm);
            onDone();
          }}
        />
      );
    case "tag":
      return (
        <TagDialog
          picked={dialog.picked}
          onClose={onClose}
          onTag={async (tags) => {
            const outcomes = await tagMany(await expandPicked(root, dialog.picked), tags);
            await actions.refresh();
            if (!outcomes.some((o) => o.error)) onDone(summarize(outcomes, "tagged"));
            return outcomes;
          }}
        />
      );
    case "delete":
      return <Deleting root={root} picked={dialog.picked} actions={actions} onClose={onClose} onDone={onDone} />;
    case "describe":
      return (
        <DescribeDialog
          folder={dialog.folder}
          load={() => folderDescription(root, dialog.folder)}
          onClose={onClose}
          onSave={async (text) => {
            await describeFolder(root, dialog.folder, text);
            onDone("Description saved");
          }}
        />
      );
  }
}

/** The dialogs that need nothing of the selection or the folder's data, or null. */
function standaloneDialog(dialog: NonNullable<FmDialog>, onClose: () => void, onNavigate: (path: string) => void, onNewLink?: () => void) {
  switch (dialog.kind) {
    case "share":
      return <ShareDialog target={{ type: "resource", id: dialog.resourceId }} open onOpenChange={(o) => !o && onClose()} />;
    case "newLink":
      return <NewUploadLinkDialog root={dialog.root} folder={dialog.folder} onClose={onClose} />;
    case "links":
      return <UploadLinksDialog onClose={onClose} onNew={onNewLink} />;
    case "permissions":
      return <PermissionsDialog folder={dialog.folder} onClose={onClose} />;
    case "project":
      return <AddToProjectDialog kind="resource" items={dialog.files} onClose={onClose} onNavigate={onNavigate} />;
    default:
      return null;
  }
}

/**
 * The delete dialog. It opens at once and counts the files inside the picked
 * folders itself, holding its confirm until the count is in, because the count
 * is what it exists to show and the read behind it can take seconds (#1887). A
 * count that fails is shown in the dialog with Retry.
 */
function Deleting({
  root,
  picked,
  actions,
  onClose,
  onDone,
}: {
  root: ResourceRoot;
  picked: Picked;
  actions: ReturnType<typeof useActions>;
  onClose: () => void;
  onDone: (message?: string) => void;
}) {
  const [files, setFiles] = useState<Resource[] | null>(picked.folders.length ? null : picked.files);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    if (!picked.folders.length) return;
    let live = true;
    expandPicked(root, picked).then(
      (all) => live && setFiles(all),
      (err: unknown) => live && setError(err instanceof Error ? err.message : "The folder could not be read."),
    );
    return () => {
      live = false;
    };
  }, [root, picked, attempt]);
  return (
    <DeleteDialog
      files={files}
      picked={picked}
      countError={error}
      onRetry={() => {
        setError("");
        setAttempt((n) => n + 1);
      }}
      onClose={onClose}
      onDelete={async () => {
        if (!files) return [];
        const outcomes = await deleteMany(root, files, picked.folders);
        await actions.refresh();
        if (!outcomes.some((o) => o.error)) onDone(summarize(outcomes, "deleted"));
        return outcomes;
      }}
    />
  );
}

/** Uploading is the upload dialog the file manager has open: one file, or many. */
function Uploading({
  dialog,
  root,
  paths,
  admin,
  personaNames,
  onClose,
  onShare,
}: {
  dialog: Extract<FmDialog, { kind: "upload" | "uploadMany" }>;
  root: ResourceRoot;
  paths: string[];
  admin: boolean;
  personaNames: string[];
  onClose: () => void;
  onShare: (resourceId: string) => void;
}) {
  const folders = dialog.root.key === root.key ? paths : [];
  if (dialog.kind === "uploadMany") {
    return (
      <BulkUploadModal
        personaNames={personaNames}
        destination={dialog.root.target}
        folder={dialog.folder}
        folders={folders}
        initial={dialog.files}
        onClose={onClose}
      />
    );
  }
  return (
    <UploadModal
      admin={admin}
      personaNames={personaNames}
      destination={dialog.root.target}
      folder={dialog.folder}
      folders={folders}
      onClose={onClose}
      onUploaded={dialog.share ? (r) => onShare(r.id) : undefined}
    />
  );
}
