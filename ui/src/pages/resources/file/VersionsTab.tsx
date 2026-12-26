import { useRestoreFile } from "@/api/portal/hooks/filePage";
import type { FileApprovalState } from "@/api/portal/hooks/approvals";
import { useNames } from "@/api/portal/hooks/names";
import { VersionHistoryPanel } from "@/components/VersionHistoryPanel";
import { Button } from "@/components/ui/button";
import { plural } from "@/lib/values";
import type { Navigate } from "@/pages/assets/parts/AssetsFrame";
import { useAuthStore } from "@/stores/auth";
import type { FileDoingHere } from "./Head";
import type { FileThing } from "./thing";

interface Props {
  thing: FileThing;
  approvals: Map<number, FileApprovalState>;
  onView: (version: number) => void;
  onDo: (what: FileDoingHere) => void;
  onNavigate: Navigate;
}

/** Every version of the file that is kept. */
export function VersionsTab({ thing, approvals, onView, onDo, onNavigate }: Props) {
  const { id, file, can, versions, current, mostVersions, versionsFailed, againVersions } = thing;
  const restore = useRestoreFile(id);
  const me = useAuthStore((s) => s.user?.email);
  const names = useNames((versions ?? []).map((v) => v.created_by));
  return (
    <>
      <VersionHistoryPanel
        versions={versions ?? []}
        currentVersion={current ?? 0}
        isLoading={!versions && !versionsFailed}
        failed={versionsFailed && !versions}
        onRetry={againVersions}
        compare={{ kind: "resource", assetId: id, assetName: file.filename, contentType: file.mime_type }}
        approvals={approvals}
        onNavigate={onNavigate}
        whoOf={(v) => ({ email: v.created_by, name: v.created_by === me ? "You" : names[v.created_by.toLowerCase()] })}
        goBack={can ? { run: async (version) => { await restore.mutateAsync(version); } } : undefined}
        action={can && <Button type="button" variant="outline" onClick={() => onDo("version")}>New version…</Button>}
        onView={onView}
      />
      {Boolean(mostVersions) && <p className="text-muted-foreground">Only the latest {plural(mostVersions!, "version")} are kept.</p>}
    </>
  );
}
