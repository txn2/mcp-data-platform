import type { SiteReleaseDetail } from "@/api/portal/hooks/sites";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { fileRoute } from "./siteFormat";

// ReleaseWarnings is what a release's source holds or reads to no effect
// (#2960). The server sends any only to the people who manage the site.
export function ReleaseWarnings({ site, release, onNavigate }: { site: string; release: SiteReleaseDetail; onNavigate: (path: string) => void }) {
  const warnings = release.warnings ?? [];
  if (warnings.length === 0) return null;
  return (
    <SectionCard
      className="border-amber-300 dark:border-amber-800"
      data-testid="release-warnings"
      title={
        <span className="flex items-center gap-2">
          Warnings <Badge variant="warning">{warnings.length}</Badge>
        </span>
      }
    >
      <p className="mb-2 text-sm text-muted-foreground">The release published. These may not be what you meant.</p>
      <div className="overflow-x-auto">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>File</TableHead>
              <TableHead>Line</TableHead>
              <TableHead>Warning</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {warnings.map((w) => (
              <TableRow key={`${w.file}:${w.line ?? 0}:${w.message}`}>
                <TableCell className="whitespace-normal break-all font-mono text-sm">
                  <button type="button" className="text-left text-primary hover:underline" onClick={() => onNavigate(fileRoute(site, release.number, w.file))}>
                    {w.file}
                  </button>
                </TableCell>
                <TableCell>{w.line || ""}</TableCell>
                <TableCell className="whitespace-normal">{w.message}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </SectionCard>
  );
}
