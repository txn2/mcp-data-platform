import { useAsset } from "@/api/portal/hooks";
import { useResource } from "@/api/resources/hooks";
import type { FileSent } from "@/api/admin/types";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { entityHref, parseRef } from "@/lib/entityRefs";
import { formatBytes, shortDigest } from "@/lib/format";
import { displayRef } from "@/lib/refScheme";
import { shortRef } from "./requestText";

// The stored files a call sent (#3201): which part of the request each was,
// and exactly which version. The record holds no name; the reader's own access
// decides whether they see one.

const partName = (file: FileSent) => file.part || "whole body";

/** The file by name, opening it, for a reader who can; its reference for one who cannot. */
function FileName({ reference, onNavigate }: { reference: string; onNavigate?: (path: string) => void }) {
  const { type, id } = parseRef(reference) ?? { type: "unknown", id: "" };
  const resource = useResource(type === "resource" ? id : "").data;
  const asset = useAsset(type === "asset" ? id : "").data;
  const name = resource ? resource.original_filename || resource.filename : asset?.name;
  const href = entityHref(type, id);
  if (!name || !href) {
    return (
      <span className="font-mono text-xs" title={displayRef(reference)}>
        {shortRef(reference)}
      </span>
    );
  }
  return (
    <Button type="button" variant="link" className="h-auto p-0 text-left break-all whitespace-normal" onClick={() => onNavigate?.(href)}>
      {name}
    </Button>
  );
}

export function FilesSent({ files, onNavigate }: { files: FileSent[]; onNavigate?: (path: string) => void }) {
  return (
    <SectionCard title="Files sent" data-testid="files-sent">
      <div className="max-sm:hidden">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Part</TableHead>
              <TableHead>File</TableHead>
              <TableHead>Version</TableHead>
              <TableHead>Size</TableHead>
              <TableHead>SHA-256</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {files.map((file, i) => (
              <TableRow key={i}>
                <TableCell className="font-mono text-xs">{partName(file)}</TableCell>
                <TableCell>
                  <FileName reference={file.reference} onNavigate={onNavigate} />
                </TableCell>
                <TableCell>v{file.version}</TableCell>
                <TableCell>{formatBytes(file.size_bytes)}</TableCell>
                <TableCell className="font-mono text-xs" title={file.sha256}>
                  {shortDigest(file.sha256)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <ul className="space-y-3 sm:hidden">
        {files.map((file, i) => (
          <li key={i} className="text-sm">
            <FileName reference={file.reference} onNavigate={onNavigate} /> v{file.version}
            <p className="text-xs text-muted-foreground">
              {partName(file)} · {formatBytes(file.size_bytes)} · SHA-256 <span title={file.sha256}>{shortDigest(file.sha256)}</span>
            </p>
          </li>
        ))}
      </ul>
    </SectionCard>
  );
}
