import { useState } from "react";
import { CircleSlash, Eye, Lock } from "lucide-react";

import type { ApprovalFile } from "@/api/portal/hooks/approvals";
import { useAssetVersions } from "@/api/portal/hooks/assets";
import { resourceFileVersion, useVersionContent, type FileVersion } from "@/api/portal/hooks/fileVersions";
import type { RequestPage } from "@/api/portal/hooks/requests";
import { useResourceVersions } from "@/api/resources/hooks";
import { exceedsInlineLimit } from "@/components/renderers/registry";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { CompareCode } from "@/components/ui/compare";
import { DocumentCard } from "@/components/ui/document-parts";
import { Say } from "@/components/ui/say";
import { comparable, completeVersion, VersionCompareDialog } from "@/components/VersionCompareDialog";
import { VersionViewDialog } from "@/components/VersionViewDialog";
import { Reading, Unseen } from "./parts";

/** The version of a file that an automation would read, beside the one it reads today. */
export function FileSubject({ page }: { page: RequestPage }) {
  const { file } = page.request;
  if (!file) return null;
  const waits = page.status === "pending";
  if (!file.kept) return <DocumentCard title={file.name}><Say small icon={CircleSlash} title={`Version ${file.version} was deleted`}>{waits && "It can no longer be approved. Decline the request so that the automations can continue."}</Say></DocumentCard>;
  if (!page.can_open) return <DocumentCard title={file.name}><Say small icon={Lock} title="You do not have access to this file">Its content cannot be shown.{waits && page.can_decide && " You can still decide, or ask the owner to share it with you first."}</Say></DocumentCard>;
  return <Versions file={file} waits={waits} />;
}

/** The versions of the file. It is a resource or an asset, so one of the two asks. */
function useVersions({ kind, id }: ApprovalFile) {
  const resource = useResourceVersions(id, kind === "resource");
  const asset = useAssetVersions(id, kind !== "resource");
  const read = kind === "resource" ? resource : asset;
  const versions = kind === "resource" ? resource.data?.versions.map(resourceFileVersion) : asset.data?.data;
  return { versions, failed: read.isError, trying: read.isFetching, again: () => void read.refetch() };
}

const readable = (name: string, v: FileVersion) => comparable(v.content_type, name) && completeVersion(v) && !exceedsInlineLimit(v.content_type, v.size_bytes, name);

function Versions({ file, waits }: { file: ApprovalFile; waits: boolean }) {
  const { versions, failed, trying, again } = useVersions(file);
  const title = file.compare_with ? `Changes since version ${file.compare_with}, the last approved version` : `Version ${file.version}`;
  if (failed) return <Unseen title={title} waits={waits} trying={trying} onAgain={again} />;
  if (!versions) return <Reading title={title} />;
  const asked = versions.find((v) => v.version === file.version);
  return asked ? <Asked title={title} file={file} waits={waits} versions={versions} asked={asked} /> : null;
}

function Asked({ title, file, waits, versions, asked }: { title: string; file: ApprovalFile; waits: boolean; versions: FileVersion[]; asked: FileVersion }) {
  const [open, setOpen] = useState<"" | "view" | "compare">("");
  const before = versions.find((v) => v.version === file.compare_with);
  const inline = [asked, before].every((v) => !v || readable(file.name, v));
  return (
    <>
      {inline ? <Texts title={title} file={file} before={before?.version} waits={waits} /> : (
        <DocumentCard title={title}><p>No preview is available for this file type. Open the file to view it.</p></DocumentCard>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={() => setOpen("view")}><Eye aria-hidden />Open version {file.version}</Button>
        {before && !inline && <Button type="button" variant="outline" onClick={() => setOpen("compare")}>Compare with version {before.version}</Button>}
      </div>
      {open === "view" && <VersionViewDialog file={file} version={asked} onClose={() => setOpen("")} />}
      {open === "compare" && before && (
        <VersionCompareDialog file={file} contentType={asked.content_type} versions={versions} currentVersion={versions[0]!.version} pair={{ from: before.version, to: asked.version }} waiting={waits ? asked.version : undefined} onClose={() => setOpen("")} />
      )}
    </>
  );
}

function Texts({ title, file, before, waits }: { title: string; file: ApprovalFile; before?: number; waits: boolean }) {
  const now = useVersionContent(file.id, file.version, file.kind);
  const was = useVersionContent(before ? file.id : "", before ?? 0, file.kind);
  const both = before ? [now, was] : [now];
  const again = () => both.filter((q) => q.isError).forEach((q) => void q.refetch());
  if (both.some((q) => q.isError)) return <Unseen title={title} waits={waits} trying={both.some((q) => q.isFetching)} onAgain={again} />;
  const [after, earlier] = both.map((q) => q.data);
  if (after === undefined || both.some((q) => q.data === undefined)) return <Reading title={title} />;
  if (earlier !== undefined) return <CompareCode title={title} before={earlier} after={after} none="No differences between the versions." />;
  return (
    <>
      <CodeBlock title={title} text={after} />
      <p className="text-xs text-muted-foreground">This is the first version submitted for approval, so there is nothing to compare.</p>
    </>
  );
}
