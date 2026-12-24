import { useState, type ReactNode } from "react";
import { useAssetVersions } from "@/api/portal/hooks/assets";
import type { ApprovalFile, ApprovalRequest } from "@/api/portal/hooks/approvals";
import { resourceFileVersion, type FileVersion } from "@/api/portal/hooks/fileVersions";
import { useResourceVersions } from "@/api/resources/hooks";
import { VersionCompareDialog, comparable, completeVersion } from "@/components/VersionCompareDialog";
import { VersionViewDialog } from "@/components/VersionViewDialog";
import { exceedsInlineLimit } from "@/components/renderers/registry";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { entityHref } from "@/lib/entityRefs";
import { formatBytes, shortDigest } from "@/lib/format";
import { formatWhen } from "@/pages/scripts/runFormat";
import { StatusBadges } from "./ApprovalViews";
import { countOf } from "./planWords";

// A file version's request (#2439): one version of a resource or an asset that
// an automation needs approved before it reads it. An approver who can open the
// file reads the version here and compares it with the one approved before; one
// who cannot is told so, since being asked gives no access to it.

type Navigate = (path: string) => void;

export function FileRequest({ request: r, onNavigate }: { request: ApprovalRequest; onNavigate: Navigate }) {
  if (!r.file) return null;
  return <Versioned request={r} file={r.file} onNavigate={onNavigate} />;
}

function Versioned({ request: r, file, onNavigate }: { request: ApprovalRequest; file: ApprovalFile; onNavigate: Navigate }) {
  const versions = useVersions(file);
  const shown = versions.data.find((v) => v.version === file.version);
  const path = shown ? entityHref(file.kind, file.id) : null;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="info">File version</Badge>
        <span className="min-w-0 break-words font-medium">{path ? <Link text={file.name} path={path} onNavigate={onNavigate} /> : file.name}</span>
        <span className="text-sm text-muted-foreground">version {file.version}</span>
        <StatusBadges request={r} />
      </div>
      <FileFacts request={r} file={file} onNavigate={onNavigate} />
      {r.status === "pending" && (
        <>
          {shown && <ReadVersion file={file} version={shown} versions={versions.data} />}
          {file.kept && versions.settled && !shown && (
            <p className="text-sm text-muted-foreground">You cannot open this file, so its contents are not shown here.</p>
          )}
          <p className="text-sm text-muted-foreground" data-testid="file-rule">
            {file.kept
              ? `Approving covers version ${file.version} alone. A newer version needs its own approval.`
              : `Version ${file.version} no longer exists, so it cannot be approved.`}
          </p>
        </>
      )}
    </>
  );
}

function Link({ text, path, onNavigate }: { text: string; path: string; onNavigate: Navigate }) {
  return (
    <button type="button" className="text-left break-all text-primary hover:underline" onClick={() => onNavigate(path)}>
      {text}
    </button>
  );
}

// useVersions reads the versions of the file the reader may open, none for one
// they may not. A file is one kind or the other, so one of the two asks.
function useVersions({ kind, id }: ApprovalFile): { data: FileVersion[]; settled: boolean } {
  const isResource = kind === "resource";
  const resource = useResourceVersions(id, isResource);
  const asset = useAssetVersions(id, !isResource);
  return isResource
    ? { data: (resource.data?.versions ?? []).map(resourceFileVersion), settled: !resource.isLoading }
    : { data: asset.data?.data ?? [], settled: !asset.isLoading };
}

/** WORDS are what each kind of file is called, and how its versions are saved. */
const WORDS = {
  resource: { kind: "Resource", saved: "Uploaded by" },
  asset: { kind: "Asset", saved: "Saved by" },
};

function FileFacts({ request: r, file, onNavigate }: { request: ApprovalRequest; file: ApprovalFile; onNavigate: Navigate }) {
  const named = (r.approvers ?? []).filter((a) => a !== "administrators");
  const words = WORDS[file.kind];
  return (
    <dl className="grid grid-cols-1 gap-x-3 gap-y-1 text-sm sm:grid-cols-[150px_minmax(0,1fr)]">
      <Fact term="Needed by">
        <NeededBy request={r} file={file} onNavigate={onNavigate} />
      </Fact>
      <Fact term="Kind">{words.kind}</Fact>
      <Fact term={words.saved}>{[file.saved_by, formatWhen(file.saved_at)].filter(Boolean).join(", ")}</Fact>
      <Fact term="Size">
        {formatBytes(file.size_bytes)}
        {file.sha256 && (
          <>
            , SHA-256{" "}
            <span className="font-mono text-xs" title={file.sha256}>
              {shortDigest(file.sha256)}
            </span>
          </>
        )}
      </Fact>
      <Fact term="Approved before">{approvedBefore(file)}</Fact>
      <Fact term="Who decides">{named.length > 0 ? `${named.join(", ")}, or an administrator` : "an administrator"}</Fact>
      {r.status === "pending" && r.expires_at && <Fact term="Expires">{formatWhen(r.expires_at)}</Fact>}
    </dl>
  );
}

// NeededBy is each automation that asked, and how many of its runs wait.
function NeededBy({ request: r, file, onNavigate }: { request: ApprovalRequest; file: ApprovalFile; onNavigate: Navigate }) {
  if (file.needed_by.length === 0) return <>{r.script_name}</>;
  return file.needed_by.map((n) => (
    <p key={n.script_id}>
      <Link text={n.script} path={`/automations/${n.script_id}`} onNavigate={onNavigate} />
      {n.waiting > 0 && `, ${countOf(n.waiting, "run")} ${n.waiting === 1 ? "is" : "are"} waiting`}
    </p>
  ));
}

// approvedBefore is the newest older version somebody approved, and who did.
function approvedBefore({ approved_before: before }: ApprovalFile): string {
  if (!before) return "No version";
  return [`Version ${before.version}`, `by ${before.by}`, before.at && formatWhen(before.at)].filter(Boolean).join(", ");
}

function Fact({ term, children }: { term: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-muted-foreground">{term}</dt>
      <dd className="min-w-0 break-words">{children}</dd>
    </>
  );
}

/** readable reports whether two versions of a file can be compared here: whole, text, and small enough to read. */
function readable(name: string, ...pair: FileVersion[]): boolean {
  return pair.every((v) => comparable(v.content_type, name) && completeVersion(v) && !exceedsInlineLimit(v.content_type, v.size_bytes, name));
}

// ReadVersion opens the version asked about, and compares it with the one the
// request names.
function ReadVersion({ file, version, versions }: { file: ApprovalFile; version: FileVersion; versions: FileVersion[] }) {
  const [open, setOpen] = useState<"view" | "compare" | null>(null);
  const other = versions.find((v) => v.version === file.compare_with);
  const compares = other && readable(file.name, version, other);
  return (
    <div className="flex flex-wrap gap-2">
      <Button size="sm" variant="outline" onClick={() => setOpen("view")}>
        Open version {version.version}
      </Button>
      {compares && (
        <Button size="sm" variant="outline" onClick={() => setOpen("compare")}>
          Compare with version {other.version}
        </Button>
      )}
      {open === "view" && <VersionViewDialog file={file} version={version} onClose={() => setOpen(null)} />}
      {open === "compare" && other && (
        <VersionCompareDialog
          file={file}
          contentType={version.content_type}
          versions={versions}
          currentVersion={versions[0]?.version ?? version.version}
          pair={{ from: other.version, to: version.version }}
          waiting={version.version}
          onClose={() => setOpen(null)}
        />
      )}
    </div>
  );
}
