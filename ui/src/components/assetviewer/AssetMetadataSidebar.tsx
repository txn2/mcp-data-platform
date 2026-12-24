import type { ReactNode } from "react";
import { Pencil } from "lucide-react";
import type { Asset, AssetVersion } from "@/api/portal/types";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { ProvenancePanel } from "@/components/ProvenancePanel";
import { CollapsibleMarkdown } from "@/components/renderers/CollapsibleMarkdown";
import { TablesPanel } from "@/components/tables/TablesPanel";
import { useVersionApprovals } from "@/components/FileApproval";
import { VersionHistoryPanel } from "@/components/VersionHistoryPanel";
import { IncompleteNotice } from "@/components/IncompleteBadge";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DetailRow } from "@/components/viewer/DetailRow";
import { formatBytes } from "@/lib/format";
import { isTruncated, truncationLabel, truncationOf } from "@/lib/truncation";
import { assetSubject } from "@/lib/thumbnailSubject";
import { shortSessionId } from "@/pages/sessions/kind";
import { AssetMetadataForm } from "./AssetMetadataForm";
import { ThumbnailPanel } from "@/components/thumbnail/ThumbnailPanel";
import { PeopleSection } from "./PeopleSection";
import { ReferencesPanel } from "./ReferencesPanel";
import { ProducersPanel } from "@/components/producers/ProducersPanel";
import { UsedByAssets } from "@/components/references/UsedByAssets";
import { AssetMarksSidebar } from "@/components/assetmarks/AssetMarksSidebar";
import type { RetentionMode } from "./AssetRetentionField";
import type { MutationLike } from "./types";

type RevertMutation = MutationLike<{ assetId: string; version: number }>;

interface AssetMetadataSidebarProps {
  asset: Asset;
  editing: boolean;
  editName: string;
  editDesc: string;
  editTags: string;
  editRetentionMode: RetentionMode;
  editRetentionCustom: string;
  /** Whether this reader may set retention: the owner and an admin, not an
   * editor-share recipient, matching what the API allows. */
  canSetRetention: boolean;
  onEditNameChange: (v: string) => void;
  onEditDescChange: (v: string) => void;
  onEditTagsChange: (v: string) => void;
  onEditRetentionModeChange: (m: RetentionMode) => void;
  onEditRetentionCustomChange: (v: string) => void;
  onStartEdit: () => void;
  onSaveEdit: () => void;
  onCancelEdit: () => void;
  updateMutation: MutationLike<{
    id: string;
    name: string;
    description: string;
    tags: string[];
    // Optional: an update that did not move retention leaves the field out,
    // which is how an editor-share recipient saves a rename without sending the
    // one field the API reserves to the owner.
    max_versions?: number | null;
  }>;
  isOwner: boolean;
  isSharedEditor: boolean;
  revertMutation?: RevertMutation;
  detailRows?: { label: string; value: ReactNode }[];
  /** Where the session that produced this asset opens, when the reader can. */
  sessionPath?: (sessionId: string) => string;
  /** Where a referenced managed resource opens, per surface. */
  resourcePath?: (resourceId: string) => string;
  /** Where another asset opens for this reader, per surface. */
  assetPath?: (assetId: string) => string;
  /** Where a script that produced this asset opens for this reader (#1569). */
  scriptPath?: (scriptId: string) => string;
  onNavigate?: (path: string) => void;
  /** The Status and Verify controls, shown here on a phone, where the
   * toolbar is one row (#2601). */
  markControls?: ReactNode;
  versions?: AssetVersion[];
  versionsLoading?: boolean;
  /** Which route this reader reads an asset's stored tile through. */
  assetApiBase?: string;
}

/** AssetFacts is what the file is: its description, type, size, dates and session. */
function AssetFacts({ asset, detailRows, openSession }: Pick<AssetMetadataSidebarProps, "asset" | "detailRows"> & { openSession: ReturnType<typeof sessionOpener> }) {
  return (
    <>
      {asset.description && (
        <div className="text-sm text-muted-foreground">
          <CollapsibleMarkdown content={asset.description} maxHeightPx={120} />
        </div>
      )}
      <dl className="space-y-1.5 text-sm">
        {detailRows?.map((row) => (
          <DetailRow key={row.label} label={row.label}>
            <span className="max-w-[160px] truncate text-xs">{row.value}</span>
          </DetailRow>
        ))}
        <DetailRow label="Type">
          <span className="font-mono text-xs">{asset.content_type}</span>
        </DetailRow>
        <DetailRow label="Size">{formatBytes(asset.size_bytes)}</DetailRow>
        <DetailRow label="Created">{new Date(asset.created_at).toLocaleString()}</DetailRow>
        <DetailRow label="Updated">{new Date(asset.updated_at).toLocaleString()}</DetailRow>
        <SessionRow sessionId={asset.session_id} onOpen={openSession} />
      </dl>
    </>
  );
}

/** Everything about an asset that is not its content, for the viewer sidebar. */
export function AssetMetadataSidebar({
  asset,
  editing,
  editName,
  editDesc,
  editTags,
  editRetentionMode,
  editRetentionCustom,
  canSetRetention,
  onEditNameChange,
  onEditDescChange,
  onEditTagsChange,
  onEditRetentionModeChange,
  onEditRetentionCustomChange,
  onStartEdit,
  onSaveEdit,
  onCancelEdit,
  updateMutation,
  isOwner,
  isSharedEditor,
  revertMutation,
  detailRows,
  sessionPath,
  resourcePath,
  assetPath,
  scriptPath,
  onNavigate,
  markControls,
  versions,
  versionsLoading,
  assetApiBase,
}: AssetMetadataSidebarProps) {
  const openSession = sessionOpener(asset, sessionPath, onNavigate);
  return (
    <>
      {editing ? (
        <AssetMetadataForm
          name={editName}
          description={editDesc}
          tags={editTags}
          retentionMode={editRetentionMode}
          retentionCustom={editRetentionCustom}
          canSetRetention={canSetRetention}
          onNameChange={onEditNameChange}
          onDescriptionChange={onEditDescChange}
          onTagsChange={onEditTagsChange}
          onRetentionModeChange={onEditRetentionModeChange}
          onRetentionCustomChange={onEditRetentionCustomChange}
          onSave={onSaveEdit}
          onCancel={onCancelEdit}
          saving={updateMutation.isPending}
        />
      ) : (
        <>
          <AssetIncompleteNotice asset={asset} versions={versions} />
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-medium">Details</h3>
              {(isOwner || isSharedEditor) && (
                <Button variant="ghost" size="icon-xs" onClick={onStartEdit} title="Edit">
                  <Pencil />
                </Button>
              )}
            </div>
            <AssetFacts asset={asset} detailRows={detailRows} openSession={openSession} />
          </div>

          {onNavigate && <AttributesCard kind="asset" id={asset.id} onNavigate={onNavigate} narrow />}

          <PeopleSection assetId={asset.id} />

          {asset.tags.length > 0 && (
            <div className="space-y-2">
              <h3 className="text-sm font-medium">Tags</h3>
              <div className="flex flex-wrap gap-1.5">
                {asset.tags.map((tag) => (
                  <Badge key={tag} variant="muted">
                    {tag}
                  </Badge>
                ))}
              </div>
            </div>
          )}

          <div className="border-t pt-4">
            {/*
              Keyed by asset so the panel's own state — which earlier captures
              are open — belongs to the asset it was opened on. The viewer is
              reached with an assetId prop rather than remounted per route, so
              without this the panel carries one asset's disclosures onto the
              next one's captures.
            */}
            <ProvenancePanel
              key={asset.id}
              assetId={asset.id}
              provenance={asset.provenance}
              onOpenSession={openSession}
            />
          </div>

          {/*
            Registering an asset's file as a table puts its contents in a
            schema everyone with the connection can read, so it is the owner's
            call and an editor share does not carry it (#1327). The panel is
            absent entirely unless the asset is a CSV or JSON lines and
            somewhere can hold the table.
          */}
          <TablesPanel
            kind="asset"
            id={asset.id}
            contentType={asset.content_type}
            filename={fileNameOf(asset.s3_key)}
            canModify={isOwner}
          />

          {/*
            What this asset's content references (#1475, #1488) and what
            references it back. Both panels decide for themselves whether to
            render: an asset that references nothing, with a reader who cannot
            add one, is shown nothing.
          */}
          {/* Verified, Linked from and Status history (#2503, #2432, #2502). */}
          <MarkControlsRow controls={markControls} />
          <AssetMarksSidebar asset={asset} assetPath={assetPath} onNavigate={onNavigate} />

          <ReferencesPanel
            assetId={asset.id}
            resourcePath={resourcePath}
            assetPath={assetPath}
            onNavigate={onNavigate}
          />

          <UsedByAssets
            target={{ kind: "asset", id: asset.id }}
            assetPath={assetPath}
            onNavigate={onNavigate}
            className="border-t pt-4"
          />

          {/*
            What wrote this asset (#1569). It sits beside the provenance panel
            above rather than replacing it: provenance answers which data calls
            the content was built from, and this answers who did the building.
            An asset written before the relation existed lists nothing and the
            panel is absent, rather than claiming nothing wrote it.
          */}
          <ProducersPanel
            target={{ kind: "asset", id: asset.id }}
            scriptPath={scriptPath}
            sessionPath={sessionPath}
            onNavigate={onNavigate}
            className="border-t pt-4"
          />

          {/*
            The tile everyone else sees of this asset, and the way back from one
            that shows the wrong thing (#1497). It sits under the two reference
            sections because a wrong tile is most often a picture of a reference
            that did not load.
          */}
          <ThumbnailPanel
            subject={assetSubject(asset, assetApiBase)}
            canModify={isOwner}
          />

          <Versions
            asset={asset}
            versions={versions}
            loading={versionsLoading ?? false}
            published={publishedFor(asset, isOwner, isSharedEditor)}
            revertMutation={isOwner || isSharedEditor ? revertMutation : undefined}
            onNavigate={onNavigate}
          />
        </>
      )}
    </>
  );
}

/** The asset's versions, each with where it stands when an automation asked to
 * have it approved (#2439). */
function Versions({
  asset,
  versions,
  loading,
  published,
  revertMutation,
  onNavigate,
}: {
  asset: Asset;
  versions?: AssetVersion[];
  loading: boolean;
  /** Readers are served the published version as the newest, so only the owner
   * and editors see it marked (#2510). */
  published?: number;
  /** Makes an earlier version the current one; left out for a reader. */
  revertMutation?: RevertMutation;
  onNavigate?: (path: string) => void;
}) {
  const kept = versions ?? [];
  const approvals = useVersionApprovals("asset", kept.length > 0 ? asset.id : "");
  if (kept.length === 0) return null;
  return (
    <div className="border-t pt-4">
      <VersionHistoryPanel
        versions={kept}
        currentVersion={asset.current_version}
        isLoading={loading}
        compare={{ assetId: asset.id, assetName: asset.name, contentType: asset.content_type }}
        publishedVersion={published}
        approvals={approvals}
        onNavigate={onNavigate}
        goBack={revertMutation && { run: (version) => new Promise((resolve, reject) => revertMutation.mutate({ assetId: asset.id, version }, { onSuccess: () => resolve(), onError: reject })) }}
      />
    </div>
  );
}

/** The published version to mark (#2510): the owner's and an editor's to see. */
function publishedFor(asset: Asset, isOwner: boolean, isSharedEditor: boolean): number | undefined {
  return isOwner || isSharedEditor ? asset.published_version : undefined;
}

/** fileNameOf is the last segment of an object key, which is what the file is
 * called and what a suggested table name is built from. */
function fileNameOf(key: string): string {
  const idx = key.lastIndexOf("/");
  return idx >= 0 ? key.slice(idx + 1) : key;
}

/**
 * sessionOpener returns the click handler that walks from this asset to the
 * session that made it, or undefined when the walk is not on offer. It needs
 * all three: an id to walk to, a route for this reader, and a way to navigate.
 * Missing any one of them, the id is not shown at all rather than shown as a
 * control that goes nowhere.
 */
function sessionOpener(
  asset: Asset,
  sessionPath?: (sessionId: string) => string,
  onNavigate?: (path: string) => void,
): (() => void) | undefined {
  if (!asset.session_id || !sessionPath || !onNavigate) return undefined;
  return () => onNavigate(sessionPath(asset.session_id));
}

/** The session that produced this asset, as a link to it. */
function SessionRow({
  sessionId,
  onOpen,
}: {
  sessionId: string;
  onOpen?: () => void;
}) {
  if (!onOpen) return null;
  return (
    <DetailRow label="Session">
      <button
        type="button"
        onClick={onOpen}
        title={sessionId}
        className="max-w-[160px] truncate font-mono text-xs text-primary hover:underline"
      >
        {shortSessionId(sessionId)}
      </button>
    </DetailRow>
  );
}

/** AssetIncompleteNotice marks an asset whose current version an export cut at
 * a limit (#2057). The asset carries the reserved tag while that holds; the
 * version says at what limit. */
function AssetIncompleteNotice({ asset, versions }: { asset: Asset; versions?: AssetVersion[] }) {
  if (!isTruncated(asset.tags)) {
    return null;
  }
  const current = versions?.find((v) => v.version === asset.current_version);
  return <IncompleteNotice label={truncationLabel(truncationOf(current?.metadata))} />;
}

/** MarkControlsRow is the Status and Verify controls on a phone, or nothing. */
function MarkControlsRow({ controls }: { controls?: ReactNode }) {
  if (!controls) return null;
  return (
    <div className="flex flex-wrap items-center gap-2" data-testid="phone-mark-controls">
      {controls}
    </div>
  );
}
