import { useState } from "react";
import { atLeast, type ProjectView } from "@/api/portal/hooks/projects";
import { useResources } from "@/api/resources/hooks";
import type { Resource } from "@/api/resources/types";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { UploadModal } from "@/pages/resources/modals/UploadModal";
import { formatDate } from "./projectFormat";

// UPLOAD_FOLDER is the folder an upload is offered when the project has none
// yet; every resource is filed under a folder.
export const UPLOAD_FOLDER = "general";

// ProjectResources is the project's own Resources folder (#2892): everyone
// who can open the project reads it, its Leads and Members add to it through
// the same upload dialog every library uses.
export function ProjectResources({ view, onNavigate }: { view: ProjectView; onNavigate: (path: string) => void }) {
  const [query, setQuery] = useState("");
  const list = useResources({ scope: "project", scope_id: view.id, q: query.trim() || undefined, sort: "name" });
  const [uploading, setUploading] = useState(false);
  const rows = list.data?.resources ?? [];
  const folders = [...new Set(rows.map((r) => r.path).filter(Boolean))];

  return (
    <section aria-label="Project resources" className="space-y-3 rounded-xl border bg-card p-4">
      <div className="flex flex-wrap items-center gap-2">
        <Input type="search" aria-label="Search this project's resources" placeholder="Search this project's resources" className="h-9 w-full sm:w-80" value={query} onChange={(e) => setQuery(e.target.value)} />
        {atLeast(view, "member") && (
          <Button size="sm" className="ml-auto" onClick={() => setUploading(true)}>
            Upload
          </Button>
        )}
      </div>
      {uploading && (
        <UploadModal
          onClose={() => setUploading(false)}
          admin={false}
          personaNames={[]}
          destination={{ scope: "project", scope_id: view.id }}
          folder={folders[0] ?? UPLOAD_FOLDER}
          folders={folders}
        />
      )}
      <ResourceList list={list} rows={rows} query={query} onNavigate={onNavigate} />
    </section>
  );
}

type ResourceListQuery = ReturnType<typeof useResources>;

function ResourceList({ list, rows, query, onNavigate }: { list: ResourceListQuery; rows: Resource[]; query: string; onNavigate: (path: string) => void }) {
  if (list.error) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{list.error.message}</AlertDescription>
      </Alert>
    );
  }
  if (rows.length === 0) {
    const empty = list.isLoading ? "Loading…" : query ? "No resource matches the search." : "No resources in this project yet.";
    return <p className="py-6 text-center text-sm text-muted-foreground">{empty}</p>;
  }
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Name</TableHead>
          <TableHead>Folder</TableHead>
          <TableHead>Added by</TableHead>
          <TableHead>Updated</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((r) => (
          <TableRow key={r.id}>
            <TableCell className="whitespace-normal">
              <button type="button" className="font-medium hover:underline" onClick={() => onNavigate(`/resources/${encodeURIComponent(r.id)}`)}>
                {r.display_name || r.filename}
              </button>
            </TableCell>
            <TableCell>{r.path ? `/${r.path}` : "/"}</TableCell>
            <TableCell>{r.uploader_email || "—"}</TableCell>
            <TableCell>{formatDate(r.updated_at)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
