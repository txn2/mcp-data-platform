import { useMemo, useState } from "react";
import { atLeast, useUnlinkItem, type ProjectView } from "@/api/portal/hooks/projects";
import { usePersonas } from "@/api/admin/hooks";
import { Button } from "@/components/ui/button";
import { FileManager } from "@/pages/resources/browser/FileManager";
import { isPlatformAdmin, PROJECT_PREFIX } from "@/pages/resources/scopes";
import { useAuthStore } from "@/stores/auth";
import { ItemSection } from "./ItemSection";
import { LinkItemDialog } from "./LinkItemDialog";

// ProjectResources is the project's Resources tab (#2989): the Resources
// browser itself, opened at the project's folder, so its files are the files
// Resources shows under Projects, and below it the files and folders linked
// to the project from other libraries, each where it lives, never copied.
export function ProjectResources({ view, location, onNavigate }: { view: ProjectView; location: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  const user = useAuthStore((s) => s.user);
  const { data: personaData } = usePersonas(isPlatformAdmin(user));
  const personaNames = useMemo(() => (personaData?.personas ?? []).map((p) => p.name), [personaData]);
  const base = `/projects/${encodeURIComponent(view.id)}/resources`;
  const root = PROJECT_PREFIX + view.id;
  return (
    <div className="space-y-4">
      <div className="flex justify-end">
        <Button size="sm" variant="outline" onClick={() => onNavigate(`/resources/lib/${encodeURIComponent(root)}`)}>
          Open in Resources
        </Button>
      </div>
      <FileManager
        admin={false}
        user={user}
        personaNames={personaNames}
        basePath={base}
        location={location}
        onNavigate={onNavigate}
        defaultRoot={root}
        filePath={(id) => `/resources/${encodeURIComponent(id)}`}
      />
      <FromOtherLibraries view={view} onNavigate={onNavigate} />
    </div>
  );
}

/** FromOtherLibraries is the resources and folders linked to the project from any library (#2989). */
function FromOtherLibraries({ view, onNavigate }: { view: ProjectView; onNavigate: (path: string) => void }) {
  const [adding, setAdding] = useState(false);
  const unlink = useUnlinkItem(view.id);
  const items = [...(view.items.resource ?? []), ...(view.items.resource_folder ?? [])];
  const member = atLeast(view, "member");
  if (items.length === 0) {
    return (
      <section aria-label="From other libraries" className="flex flex-wrap items-center gap-3 rounded-xl border bg-card px-4 py-3 text-sm">
        <span className="font-semibold">From other libraries</span>
        <span className="text-muted-foreground">Files and folders linked here stay where they live.</span>
        {member && (
          <Button size="sm" variant="outline" className="ml-auto" onClick={() => setAdding(true)}>
            Add from my libraries
          </Button>
        )}
        {adding && <LinkItemDialog view={view} kind="resource" onClose={() => setAdding(false)} />}
      </section>
    );
  }
  return (
    <>
      <ItemSection
        title="From other libraries"
        kinds={["resource", "resource_folder"]}
        items={items}
        canUnlink={member}
        onNavigate={onNavigate}
        onUnlink={(it) => unlink.mutate({ kind: it.kind, item: it.id })}
        onLink={member ? () => setAdding(true) : undefined}
      />
      {adding && <LinkItemDialog view={view} kind="resource" onClose={() => setAdding(false)} />}
    </>
  );
}
