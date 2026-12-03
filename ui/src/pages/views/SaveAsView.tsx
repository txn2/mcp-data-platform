import { useState } from "react";
import { Bookmark } from "lucide-react";
import { useCreateView, type ViewFilters } from "@/api/portal/hooks/views";
import { Button } from "@/components/ui/button";
import { ViewFormDialog } from "./ViewFormDialog";
import { cleanFilters, hasFilters } from "./viewText";

/** The Assets page's filters, as Save as view reads them. */
export interface AssetListFilters {
  scope: "mine" | "shared" | "all";
  search: string;
  contentType: string;
  tag: string;
  owners: string[];
  status: string;
  verified: boolean;
  sort: { key: string; dir: string };
}

/** The view filters the Assets page's filters make. */
export function filtersFromAssets(a: AssetListFilters): ViewFilters {
  return cleanFilters({
    scope: a.scope,
    q: a.search.trim(),
    content_types: a.contentType ? [a.contentType] : [],
    tags: a.tag ? [a.tag] : [],
    authors: a.owners,
    status: a.status,
    verified: a.verified,
  });
}

/**
 * SaveAsView is the Assets page's Save as view (#2505): shown once a filter
 * is set, it opens the view form with those filters and opens the view saved.
 */
export function SaveAsView({ filters, onNavigate }: { filters: AssetListFilters; onNavigate: (path: string) => void }) {
  const create = useCreateView();
  const [open, setOpen] = useState(false);
  const viewFilters = filtersFromAssets(filters);
  if (!hasFilters(viewFilters)) return null;
  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
        <Bookmark />
        Save as view
      </Button>
      {open && (
        <ViewFormDialog
          mode="create"
          title="Save as view"
          initialFilters={viewFilters}
          initialSort={`${filters.sort.key}:${filters.sort.dir}`}
          onSave={async (def) => {
            const v = await create.mutateAsync(def);
            onNavigate(`/views/${v.id}`);
          }}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  );
}
