import { useRestoreVersion } from "@/api/portal/hooks/assetPage";
import { useNames } from "@/api/portal/hooks/names";
import { useVersionApprovals } from "@/components/FileApproval";
import { CardAct, FactCard } from "@/components/reading/FactCard";
import { VersionHistoryPanel } from "@/components/VersionHistoryPanel";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import type { Navigate } from "../parts/AssetsFrame";
import type { AssetDoingHere } from "./Head";
import type { AssetThing } from "./thing";

interface Props {
  thing: AssetThing;
  onView: (version: number) => void;
  onDo: (what: AssetDoingHere) => void;
  onNavigate: Navigate;
}

const sayKept = (most?: number | null) => (most === 0 ? "All versions are kept." : most ? `The latest ${plural(most, "version")} are kept.` : "Older versions are deleted according to the default limit.");

/** Every version of the asset, and how many of them are kept. */
export function VersionsTab({ thing, onView, onDo, onNavigate }: Props) {
  const { id, asset, can, versions, versionsFailed, againVersions } = thing;
  const restore = useRestoreVersion(id);
  const approvals = useVersionApprovals("asset", can ? id : "");
  const me = useAuthStore((s) => s.user?.email);
  const names = useNames((versions ?? []).map((v) => v.created_by));
  return (
    <>
      <VersionHistoryPanel
        versions={versions ?? []}
        currentVersion={asset.current_version}
        publishedVersion={can && asset.published_version ? asset.published_version : undefined}
        isLoading={!versions && !versionsFailed}
        failed={versionsFailed && !versions}
        onRetry={againVersions}
        compare={{ assetId: id, assetName: asset.name, contentType: asset.content_type }}
        approvals={approvals}
        onNavigate={onNavigate}
        whoOf={(v) => ({ email: v.created_by, name: v.created_by === me ? "You" : names[v.created_by.toLowerCase()] })}
        goBack={can ? { run: async (version) => { await restore.mutateAsync(version); } } : undefined}
        onView={onView}
      />
      {can && (
        <FactCard title="Version history limit" action={<CardAct about="how many versions are kept" onClick={() => onDo("keep")}>Change…</CardAct>}>
          <p className="text-muted-foreground">{sayKept(asset.max_versions)} The version shown to readers is always kept.</p>
        </FactCard>
      )}
    </>
  );
}
