import { useState } from "react";
import { FileQuestion } from "lucide-react";
import { useAsset, useMarkReadAbout, useAssetContent, useUpdateAsset, useDeleteAsset, useUpdateAssetContent, useCopyAsset, useAssetVersions, useRevertVersion, useVersionContent } from "@/api/portal/hooks";
import { AssetViewer } from "@/components/AssetViewer";
import { NoAccess } from "@/components/access/RequestAccessPanel";
import { EmptyState } from "@/components/patterns/EmptyState";
import { Button } from "@/components/ui/button";
import { FeedbackButton } from "@/components/feedback/FeedbackButton";
import { SharedPageLink } from "@/components/share/SharedPageLink";
import { mySessionPath } from "@/pages/activity/routes";
import { useAuthStore } from "@/stores/auth";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { useRecordOpen } from "@/api/portal/hooks/library";
import { StarButton } from "@/components/library/StarButton";
import { AssetMarkControls } from "@/components/assetmarks/AssetMarkControls";
import { AssetLinkProvider } from "@/components/assetmarks/AssetLinkProvider";
import { publishedControls } from "@/components/assetmarks/PublishedVersion";

interface Props {
  assetId: string;
  onNavigate: (path: string) => void;
  onBack: () => void;
}

export function AssetViewerPage({ assetId, onNavigate, onBack }: Props) {
  const { data: asset, isLoading } = useAsset(assetId);
  const { data: content, error: contentError, refetch: refetchContent } = useAssetContent(assetId, asset);
  const updateMutation = useUpdateAsset();
  const deleteMutation = useDeleteAsset();
  const contentUpdateMutation = useUpdateAssetContent();
  const copyMutation = useCopyAsset();
  const isAdmin = useAuthStore((s) => s.isAdmin());
  // An editor sees the asset's earlier versions; a viewer only when their
  // persona's Earlier versions setting is on, and otherwise the current
  // version only, with no version number and no comparison (#2226, #2290).
  // The server reports an external person's share as viewer.
  const { history } = usePortalAccess();
  const seesHistory =
    asset != null && (asset.is_owner !== false || isAdmin || asset.share_permission === "editor" || history);
  const { data: versionsData, isLoading: versionsLoading } = useAssetVersions(assetId, seesHistory);
  const revertMutation = useRevertVersion();
  const [selectedVersion, setSelectedVersion] = useState<number | null>(null);

  const needsVersionContent = selectedVersion != null && asset != null && selectedVersion !== asset.current_version;
  const { data: versionContent, isLoading: versionContentLoading } = useVersionContent(
    assetId,
    needsVersionContent ? selectedVersion : 0,
  );

  const isOwner = asset?.is_owner ?? true;
  const sharePermission = asset?.share_permission;

  // Opening the asset is what Recent and the Unused counts read (#2504,
  // #2509). Reported once the asset has loaded, so an id the reader cannot
  // open records nothing.
  useRecordOpen("asset", asset?.id);
  useMarkReadAbout(asset?.id);

  // An asset this reader cannot open offers a request to its owner (#2090).
  if (!isLoading && !asset) {
    return (
      <NoAccess
        type="asset"
        id={assetId}
        notFound={
          <EmptyState icon={FileQuestion} action={<Button variant="outline" size="sm" onClick={onBack}>Back</Button>}>
            <p className="font-medium">Asset not found</p>
          </EmptyState>
        }
      />
    );
  }

  const canEditMarks = isOwner || sharePermission === "editor" || isAdmin;
  // The published version is the owner's, an editor's and an administrator's
  // to choose (#2510); a reader is served it as the newest and sees neither.
  const published = publishedControls({
    asset,
    canEdit: canEditMarks,
    selected: selectedVersion,
    onSelect: seesHistory ? setSelectedVersion : undefined,
  });
  const markControls = asset ? (
    <>
      <AssetMarkControls asset={asset} canEdit={canEditMarks} />
      {published.menu}
    </>
  ) : null;

  return (
    // Links to other assets in the content open their pages here (#2432).
    <AssetLinkProvider assetId={assetId} onNavigate={onNavigate}>
      <AssetViewer
        asset={asset}
        content={content}
        contentError={contentError}
        onRetryContent={() => void refetchContent()}
        isLoading={isLoading}
        contentUrl={`/api/v1/portal/assets/${assetId}/content`}
        onBack={onBack}
        onNavigate={onNavigate}
        updateMutation={updateMutation}
        deleteMutation={deleteMutation}
        contentUpdateMutation={isOwner || sharePermission === "editor" ? contentUpdateMutation : undefined}
        copyMutation={!isOwner ? copyMutation : undefined}
        isOwner={isOwner}
        sharePermission={sharePermission}
        // Only the owner is offered the session: a session refuses everyone but
        // its own caller, so on a shared asset this link would lead to a
        // not-found (#1319).
        sessionPath={isOwner ? mySessionPath : undefined}
        // A referenced file opens in the reader's own resource library. The panel
        // only links the ones the server said this reader can open on their own.
        resourcePath={(resourceId) => `/resources/${encodeURIComponent(resourceId)}`}
        // A referenced asset, and an asset referencing this one, open in the
        // reader's own asset library. Both lists only link the ones the server
        // said this reader can open on their own.
        assetPath={(id) => `/assets/${encodeURIComponent(id)}`}
        // A script that wrote this asset opens on the reader's own scripts
        // section, which shows it to its owner and to an administrator and
        // answers everybody else not-found -- the same rule its page applies.
        scriptPath={(id) => `/automations/${encodeURIComponent(id)}`}
        collectable
        versions={seesHistory ? versionsData?.data : undefined}
        versionsLoading={seesHistory && versionsLoading}
        revertMutation={revertMutation}
        selectedVersion={selectedVersion}
        onSelectVersion={setSelectedVersion}
        versionContent={needsVersionContent ? versionContent : undefined}
        versionContentLoading={needsVersionContent ? versionContentLoading : false}
        toolbarExtra={
          <>
            <StarButton kind="asset" id={assetId} />
            {markControls}
            <SharedPageLink />
            <FeedbackButton
              target={{ type: "asset", id: assetId, version: asset?.current_version }}
              canModerate={isOwner || sharePermission === "editor"}
            />
          </>
        }
        // A phone's one-row toolbar takes Feedback as an icon with its count;
        // the shared page is an item of its More menu there (#2601).
        phoneToolbarExtra={
          <>
            <StarButton kind="asset" id={assetId} variant="icon" />
            <FeedbackButton
              target={{ type: "asset", id: assetId, version: asset?.current_version }}
              canModerate={isOwner || sharePermission === "editor"}
              compact
            />
          </>
        }
        // Status and Verify take a row of their own on a phone (#2502, #2503).
        phoneMarkControls={markControls}
        contentNotes={published.note}
      />
    </AssetLinkProvider>
  );
}
