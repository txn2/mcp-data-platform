import { useMemo, type ReactNode } from "react";
import { useSiteCompare, type SiteFile } from "@/api/portal/hooks/sites";
import { useSiteFileDiff } from "@/api/portal/hooks/siteFiles";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { UnifiedDiff } from "./SiteDiff";
import { formatBytes } from "./siteFormat";

// ChangesFrom is what a release changed from the one before it (#2590): each
// file added, changed or deleted, by its path alone. The people who manage the
// site see what changed in each page instead (ComparePages): an earlier release
// can hold what a later one took out.

/** Each file's size in the release before and the release shown, for the Size column (#2895). */
export interface ChangeSizes {
  before: SiteFile[];
  after: SiteFile[];
}

export function ChangesFrom({ site, from, to, title, sizes }: { site: string; from: number; to: number; title: string; sizes?: ChangeSizes }) {
  const { data, isLoading, error } = useSiteCompare(site, from, to);
  const sizeOf = useSizes(sizes);
  const rows = data
    ? [
        ...data.changed.map((p) => ({ p, label: "Changed", variant: "info" as const })),
        ...data.added.map((p) => ({ p, label: "Added", variant: "success" as const })),
        ...data.removed.map((p) => ({ p, label: "Deleted", variant: "danger" as const })),
      ]
    : [];
  return (
    <SectionCard title={title} action={data && <span className="text-xs text-muted-foreground">{countLine(rows.length)}</span>}>
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
      ) : isLoading ? (
        <p className="text-sm text-muted-foreground">Comparing…</p>
      ) : rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">No file changed; only the redirect map or the note did.</p>
      ) : (
        <div className="overflow-x-auto" data-testid="release-changes">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Path</TableHead>
                <TableHead>Change</TableHead>
                {sizes && <TableHead>Size</TableHead>}
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((r) => (
                <TableRow key={r.label + r.p}>
                  <TableCell className="whitespace-normal break-all font-mono text-sm">{r.p}</TableCell>
                  <TableCell>
                    <Badge variant={r.variant}>{r.label}</Badge>
                  </TableCell>
                  {sizes && <TableCell className="text-sm text-muted-foreground">{sizeOf(r.p, r.label)}</TableCell>}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
    </SectionCard>
  );
}

/** useSizes reads a changed file's size before and after: "18.2 KB → 19.6 KB", or one side for an added or deleted file. */
export function useSizes(sizes?: ChangeSizes): (path: string, label: string) => string {
  return useMemo(() => {
    const before = new Map((sizes?.before ?? []).map((f) => [f.path, f.size]));
    const after = new Map((sizes?.after ?? []).map((f) => [f.path, f.size]));
    const fmt = (n?: number) => (n === undefined ? "" : formatBytes(n));
    return (path: string, label: string) => {
      if (label.toLowerCase() === "added") return fmt(after.get(path));
      if (label === "Deleted" || label === "removed") return fmt(before.get(path));
      const a = fmt(before.get(path));
      const b = fmt(after.get(path));
      return a && b ? `${a} → ${b}` : a || b;
    };
  }, [sizes]);
}

function countLine(n: number): string {
  return `${n} ${n === 1 ? "file" : "files"} changed`;
}

/** FileChangeDialog is one source file's change between two releases as a diff. */
export function FileChangeDialog({ site, path, from, to, onClose }: { site: string; path: string; from: number; to: number; onClose: () => void }) {
  const { data, error } = useSiteFileDiff(site, path, from, to);
  return (
    <ChangeDialog title={`${path}, release ${from} to ${to}`} error={error} loading={!data} onClose={onClose}>
      <UnifiedDiff text={data?.diff ?? ""} />
    </ChangeDialog>
  );
}

/** ChangeDialog holds one file's change, or why it could not be read. */
export function ChangeDialog({ title, error, loading, onClose, children }: { title: string; error: Error | null; loading: boolean; onClose: () => void; children: ReactNode }) {
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle className="break-all">{title}</DialogTitle>
        </DialogHeader>
        {error ? (
          <Alert variant="destructive">
            <AlertDescription>{error.message}</AlertDescription>
          </Alert>
        ) : loading ? (
          <p className="text-sm text-muted-foreground">Loading…</p>
        ) : (
          <div className="min-w-0 space-y-2">{children}</div>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
