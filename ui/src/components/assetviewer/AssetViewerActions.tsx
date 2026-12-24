import type { ReactNode } from "react";
import { Share2, Trash2, Download, Copy, FileCode, FolderKanban, FolderPlus, MoreHorizontal } from "lucide-react";
import type { SharePermission } from "@/api/portal/types";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { DownloadControl } from "@/components/download/DownloadControl";
import { useIsMobile } from "@/hooks/useIsMobile";
import type { DownloadProgress } from "@/lib/download";
import type { MutationLike } from "./types";

interface AssetViewerActionsProps {
  toolbarExtra?: ReactNode;
  isOwner: boolean;
  // canShare is the reader's persona allowing sharing (#2241). Share is
  // the owner's and an editor's, and only when their persona lets them share.
  canShare?: boolean;
  sharePermission?: SharePermission;
  copyMutation?: MutationLike<string>;
  onDelete: () => void;
  /** Downloads the file as it was saved, where Download gives an offline copy. */
  onOriginal?: () => void;
  // onDownload is absent when there is nothing to download, and the action is
  // not offered. The persona's PDF export setting governs only the PDF
  // (#2257): downloading reads the same bytes viewing does.
  onDownload?: () => void;
  /** How far the download Download started has got, null when none runs (#2614). */
  downloadProgress?: DownloadProgress | null;
  onCopyToMyAssets: () => void;
  onShare: () => void;
  // onAddToCollection is absent when the reader has no collection to add to
  // and cannot create one, and the action is not offered (#2260).
  onAddToCollection?: () => void;
  /** Add to project (#2990); absent where projects are not offered. */
  onAddToProject?: () => void;
}

/** What the reader can do to this asset, for the viewer header's action slot.
 * The way back, the title and the sidebar toggle belong to ViewerLayout. On a
 * phone the actions are one row: Share, when it is the reader's, stays a
 * button and the rest are in a More menu (#2390). */
export function AssetViewerActions(props: AssetViewerActionsProps) {
  const isMobile = useIsMobile();
  return isMobile ? <CompactActions {...props} /> : <FullActions {...props} />;
}

function SharedBadge({ isOwner, sharePermission }: Pick<AssetViewerActionsProps, "isOwner" | "sharePermission">) {
  if (isOwner) return null;
  return <Badge variant="warning">Shared{sharePermission === "editor" ? " (Editor)" : " (Viewer)"}</Badge>;
}

/** sharesIt is whether the reader shares the asset: its owner, and an editor, who adds people who can view it (#2940). */
export function sharesIt(p: { isOwner: boolean; sharePermission?: SharePermission }): boolean {
  return p.isOwner || p.sharePermission === "editor";
}

function CompactActions(props: AssetViewerActionsProps) {
  const { toolbarExtra, isOwner, canShare = true, sharePermission, onShare } = props;
  return (
    <>
      <SharedBadge isOwner={isOwner} sharePermission={sharePermission} />
      {toolbarExtra}
      {sharesIt(props) && canShare && (
        <Button size="icon-sm" onClick={onShare} title="Share" aria-label="Share">
          <Share2 />
        </Button>
      )}
      <MoreMenu {...props} />
    </>
  );
}

function hasMoreItems(p: AssetViewerActionsProps): boolean {
  return !!p.onDownload || !!p.onAddToCollection || !!p.onAddToProject || !!p.copyMutation || p.isOwner;
}

/** Every action but Share, as the items of the More menu; none when there is
 * nothing to put in it. */
function MoreMenu(props: AssetViewerActionsProps) {
  if (!hasMoreItems(props)) return null;
  return <MoreMenuItems {...props} />;
}

function MoreMenuItems({
  isOwner,
  copyMutation,
  onDelete,
  onDownload,
  onOriginal,
  downloadProgress,
  onCopyToMyAssets,
  onAddToCollection,
  onAddToProject,
}: AssetViewerActionsProps) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="icon-sm" title="More" aria-label="More">
          <MoreHorizontal />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {onDownload && (
          // While a download runs its status line says how far it has got;
          // the item starts no second one (#2614).
          <DropdownMenuItem onSelect={onDownload} disabled={!!downloadProgress}>
            <Download />
            Download
          </DropdownMenuItem>
        )}
        {onOriginal && (
          <DropdownMenuItem onSelect={onOriginal} disabled={!!downloadProgress}>
            <FileCode />
            Download original file
          </DropdownMenuItem>
        )}
        {onAddToCollection && (
          <DropdownMenuItem onSelect={onAddToCollection}>
            <FolderPlus />
            Add to collection
          </DropdownMenuItem>
        )}
        {onAddToProject && (
          <DropdownMenuItem onSelect={onAddToProject}>
            <FolderKanban />
            Add to project
          </DropdownMenuItem>
        )}
        {copyMutation && (
          <DropdownMenuItem onSelect={onCopyToMyAssets} disabled={copyMutation.isPending}>
            <Copy />
            {copyMutation.isPending ? "Copying..." : "Save to My Assets"}
          </DropdownMenuItem>
        )}
        {isOwner && <DeleteItem separated={!!onDownload || !!onAddToCollection} onDelete={onDelete} />}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function DeleteItem({ separated, onDelete }: { separated: boolean; onDelete: () => void }) {
  return (
    <>
      {separated && <DropdownMenuSeparator />}
      <DropdownMenuItem variant="destructive" onSelect={onDelete}>
        <Trash2 />
        Delete
      </DropdownMenuItem>
    </>
  );
}

function FullActions({
  toolbarExtra,
  isOwner,
  canShare = true,
  sharePermission,
  copyMutation,
  onDelete,
  onDownload,
  onOriginal,
  downloadProgress = null,
  onCopyToMyAssets,
  onShare,
  onAddToCollection,
  onAddToProject,
}: AssetViewerActionsProps) {
  return (
    <>
      {toolbarExtra}
      {/* An asset the reader does not own says so, and says what they may
          do with it, before any of the actions below are read. */}
      <SharedBadge isOwner={isOwner} sharePermission={sharePermission} />
      {isOwner && (
        <Button
          variant="outline"
          size="sm"
          onClick={onDelete}
          className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
        >
          <Trash2 />
          Delete
        </Button>
      )}
      {onDownload && <DownloadControl progress={downloadProgress} onClick={onDownload} onOriginal={onOriginal} />}
      <AddToMenu onCollection={onAddToCollection} onProject={onAddToProject} />
      {copyMutation && (
        <Button
          variant="outline"
          size="sm"
          onClick={onCopyToMyAssets}
          disabled={copyMutation.isPending}
          title="Save an independent copy to My Assets"
        >
          <Copy />
          {copyMutation.isPending ? "Copying..." : "Save to My Assets"}
        </Button>
      )}
      {/* Sharing is the owner's, and an editor's to add viewers (#2940),
          and only for a persona that allows sharing (#2241). */}
      {sharesIt({ isOwner, sharePermission }) && canShare && (
        <Button size="sm" onClick={onShare}>
          <Share2 />
          Share
        </Button>
      )}
    </>
  );
}

/** Add to… (#2990): a collection (#2260), offered only when there is somewhere to add to, and a project. */
function AddToMenu({ onCollection, onProject }: { onCollection?: () => void; onProject?: () => void }) {
  if (!onCollection && !onProject) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="sm">
          <FolderPlus />
          Add to…
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {onCollection && (
          <DropdownMenuItem onSelect={onCollection}>
            <FolderPlus />
            Collection
          </DropdownMenuItem>
        )}
        {onProject && (
          <DropdownMenuItem onSelect={onProject}>
            <FolderKanban />
            Project
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
