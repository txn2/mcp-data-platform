import { Tag } from "lucide-react";
import { CollapsibleMarkdown } from "@/components/renderers/CollapsibleMarkdown";
import { TablesPanel } from "@/components/tables/TablesPanel";
import { Badge } from "@/components/ui/badge";
import { DetailRow } from "@/components/viewer/DetailRow";
import { ThumbnailPanel } from "@/components/thumbnail/ThumbnailPanel";
import { formatBytes } from "@/lib/format";
import { resourceSubject } from "@/lib/thumbnailSubject";
import type { Resource } from "@/api/resources/types";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { ItemProjectsLine } from "@/components/projects/ItemProjectsLine";
import { UsagePanel } from "./UsagePanel";
import { INDEX_POLICY_LABELS } from "./IndexPolicyField";
import { ProducersPanel } from "@/components/producers/ProducersPanel";
import { UsedByAssets } from "@/components/references/UsedByAssets";
import { UsedByPrompts } from "./UsedByPrompts";
import { ServedAt } from "./ServedAt";
import { NotOnSitesYet, SiteTimesRows } from "./SiteTimes";
import { TypeField } from "./TypeField";
import { savedName } from "../shared";
import { HeadIncompleteNotice, VersionsPanel } from "./VersionsPanel";

/** SearchRow is what search reads of a file, and who decided it. */
function SearchRow({ resource: r }: { resource: Resource }) {
  if (!r.index_policy) return null;
  return (
    <DetailRow label="Search">
      <span title={r.index_policy_explicit ? "Chosen for this file" : "Set by this deployment's rules"}>{INDEX_POLICY_LABELS[r.index_policy]}</span>
    </DetailRow>
  );
}

/** Everything about a managed resource that is not its content, for the
 * viewer sidebar: what it is, what reads it, what it has been, and what it is
 * registered and attached to. */
export function ResourceSidebar({
  resource: r,
  canModify,
  onNavigate,
  scriptPath,
  sessionPath,
}: {
  resource: Resource;
  canModify: boolean;
  /** Opens another page in this surface, for the producer links (#1569). */
  onNavigate?: (path: string) => void;
  scriptPath?: (scriptId: string) => string;
  sessionPath?: (sessionId: string) => string;
}) {
  return (
    <>
      <HeadIncompleteNotice resourceId={r.id} />
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Details</h3>
        {r.description && (
          <div className="text-sm text-muted-foreground">
            <CollapsibleMarkdown content={r.description} maxHeightPx={120} />
          </div>
        )}
        <dl className="space-y-1.5 text-sm">
          {/* The name the file was given, and, when it differs, the lowercased
              address it is found at (#3026). A file filed before names were
              recorded shows its address as its name and no Address row. */}
          <DetailRow label="Name">
            <span className="break-all">{savedName(r)}</span>
          </DetailRow>
          {r.original_filename && r.original_filename !== r.filename && (
            <DetailRow label="Address">
              <span className="font-mono text-xs break-all">{r.filename}</span>
            </DetailRow>
          )}
          <DetailRow label="Type">
            <TypeField resource={r} canModify={canModify} />
          </DetailRow>
          <DetailRow label="Size">{formatBytes(r.size_bytes)}</DetailRow>
          <SearchRow resource={r} />
          <SiteTimesRows resource={r} />
          <DetailRow label="Uploader">
            <span className="block max-w-[160px] truncate text-xs">
              {r.uploader_email || r.uploader_sub}
            </span>
          </DetailRow>
          <DetailRow label="Created">{new Date(r.created_at).toLocaleString()}</DetailRow>
          <DetailRow label="Updated">{new Date(r.updated_at).toLocaleString()}</DetailRow>
        </dl>
        <NotOnSitesYet resource={r} />
      </div>

      {onNavigate && <AttributesCard kind="resource" id={r.id} onNavigate={onNavigate} narrow />}

      {/* The projects this file is in, each a link, and Add to project:
          linked where it lives, never copied (#2989). */}
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Projects</h3>
        <ItemProjectsLine kind="resource" id={r.id} name={r.display_name || r.filename} onNavigate={onNavigate ?? (() => undefined)} />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">URI</h3>
        {/* The address this resource is cited by. Revising its content keeps
            it, which is what makes a citation written against it keep
            resolving. */}
        <p className="rounded bg-muted px-2 py-1 font-mono text-xs break-all">{r.uri}</p>
      </div>

      <ServedAt resource={r} />

      {r.tags.length > 0 && (
        <div className="space-y-2">
          <h3 className="text-sm font-medium">Tags</h3>
          <div className="flex flex-wrap gap-1.5">
            {r.tags.map((t) => (
              <Badge key={t} variant="muted">
                <Tag />
                {t}
              </Badge>
            ))}
          </div>
        </div>
      )}

      <UsagePanel usage={r.usage} lastReadAt={r.last_read_at} createdAt={r.created_at} />

      <TablesPanel
        kind="resource"
        id={r.id}
        contentType={r.mime_type}
        filename={r.filename}
        canModify={canModify}
      />

      <VersionsPanel resource={r} canModify={canModify} onNavigate={onNavigate} />

      <UsedByPrompts resourceId={r.id} />

      <UsedByAssets target={{ kind: "resource", id: r.id }} />

      {/*
        What wrote this file (#1569). A resource recorded only an uploader, and
        for a managed-script run that was the script's NAME -- so a rename
        severed the link and a script that replaced the content of a file it did
        not upload left no trace at all. This is the record that survives both.
      */}
      <ProducersPanel
        target={{ kind: "resource", id: r.id }}
        scriptPath={scriptPath}
        sessionPath={sessionPath}
        onNavigate={onNavigate}
      />

      {/*
        The tile everyone else sees of this file, and the way back from one that
        shows the wrong thing. A resource is captured by the same capturer as an
        asset and stored under the same rule, and had neither the picture nor
        the button until this (#1568). It decides for itself whether to render:
        a reader who may not change the file, and a type nothing rasterizes, are
        shown nothing.
      */}
      <ThumbnailPanel subject={resourceSubject(r)} canModify={canModify} />
    </>
  );
}
