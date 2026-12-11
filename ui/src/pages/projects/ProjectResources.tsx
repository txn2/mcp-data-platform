import { useMemo, useState, type ReactNode } from "react";
import { atLeast, useUnlinkItem, type ProjectItem, type ProjectView } from "@/api/portal/hooks/projects";
import { usePersonas } from "@/api/admin/hooks";
import { Button } from "@/components/ui/button";
import { FileManager } from "@/pages/resources/browser/FileManager";
import { isPlatformAdmin, PROJECT_PREFIX } from "@/pages/resources/scopes";
import { useAuthStore } from "@/stores/auth";
import { ItemSection } from "./ItemSection";
import { LinkItemDialog } from "./LinkItemDialog";

type Nav = (path: string, opts?: { replace?: boolean }) => void;

// ProjectResources is the project's Resources tab (#2989, #2996): the
// project's own folder, kept to it (no other library, and Up stops at it),
// each folder at its own address under /projects/<id>/resources; below it
// the files and folders linked from elsewhere, each where it lives, and the
// files a linked webhook source keeps, for those who can open them.
export function ProjectResources({ view, location, onNavigate }: { view: ProjectView; location: string; onNavigate: Nav }) {
  const user = useAuthStore((s) => s.user);
  const { data: personaData } = usePersonas(isPlatformAdmin(user));
  const personaNames = useMemo(() => (personaData?.personas ?? []).map((p) => p.name), [personaData]);
  const base = `/projects/${encodeURIComponent(view.id)}/resources`;
  const root = PROJECT_PREFIX + view.id;
  return (
    <div className="space-y-4">
      <section aria-labelledby="in-this-project" className="space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 id="in-this-project" className="text-[15px] font-semibold">
            In this project
          </h2>
          <Button size="sm" variant="outline" onClick={() => onNavigate(`/resources/lib/${encodeURIComponent(root)}`)}>
            Open in Resources
          </Button>
        </div>
        <FileManager
          admin={false}
          confined
          user={user}
          personaNames={personaNames}
          basePath={base}
          location={location}
          onNavigate={onNavigate}
          defaultRoot={root}
          filePath={(id) => `/resources/${encodeURIComponent(id)}`}
        />
      </section>
      <LinkedFromElsewhere view={view} onNavigate={onNavigate} />
      <SourceFiles view={view} onNavigate={onNavigate} />
    </div>
  );
}

/** LinkedFromElsewhere is the resources and folders linked to the project from any library (#2996). */
function LinkedFromElsewhere({ view, onNavigate }: { view: ProjectView; onNavigate: Nav }) {
  const [adding, setAdding] = useState(false);
  const unlink = useUnlinkItem(view.id);
  const { items, hidden } = linkedFiles(view);
  const member = atLeast(view, "member");
  const dialog = adding && <LinkItemDialog view={view} kind="resource" onClose={() => setAdding(false)} />;
  if (items.length === 0) {
    return (
      <NothingLinked hidden={hidden} onAdd={member ? () => setAdding(true) : undefined}>
        {dialog}
      </NothingLinked>
    );
  }
  return (
    <>
      <ItemSection
        title="Linked from elsewhere"
        kinds={["resource", "resource_folder"]}
        items={items}
        hidden={hidden}
        canUnlink={member}
        onNavigate={onNavigate}
        onUnlink={(it) => unlink.mutate({ kind: it.kind, item: it.id })}
        onLink={member ? () => setAdding(true) : undefined}
        linkLabel="Add from Resources"
      />
      {dialog}
    </>
  );
}

/** linkedFiles is the resources and folders the reader opens, and how many more they cannot. */
function linkedFiles(view: ProjectView): { items: ProjectItem[]; hidden: number } {
  const hiddenOf = view.items_hidden ?? {};
  return {
    items: [...(view.items.resource ?? []), ...(view.items.resource_folder ?? [])],
    hidden: (hiddenOf.resource ?? 0) + (hiddenOf.resource_folder ?? 0),
  };
}

/** NothingLinked is Linked from elsewhere with nothing the reader opens in it. */
function NothingLinked({ hidden, onAdd, children }: { hidden: number; onAdd?: () => void; children: ReactNode }) {
  const counted = hidden === 1 ? "1 linked file you cannot open." : `${hidden} linked files you cannot open.`;
  return (
    <section aria-label="Linked from elsewhere" className="space-y-1 rounded-xl border bg-card px-4 py-3 text-sm">
      <div className="flex flex-wrap items-center gap-3">
        <span className="font-semibold">Linked from elsewhere</span>
        {onAdd && (
          <Button size="sm" variant="outline" className="ml-auto" onClick={onAdd}>
            Add from Resources
          </Button>
        )}
      </div>
      <p className="text-muted-foreground">{hidden > 0 ? counted : "Nothing linked. Link a file or folder that lives in another library to keep it here without a copy."}</p>
      {children}
    </section>
  );
}

/** sourceFiles is each linked webhook source whose files the reader may open, with their address. */
export function sourceFiles(view: Pick<ProjectView, "items">): { source: ProjectItem; files: string }[] {
  return (view.items.webhook_source ?? []).flatMap((s) => (typeof s.facts.files === "string" ? [{ source: s, files: s.facts.files }] : []));
}

/** SourceFiles lists the files each linked webhook source keeps: its compacted files and saved mail attachments (#2996). */
function SourceFiles({ view, onNavigate }: { view: ProjectView; onNavigate: Nav }) {
  const unlink = useUnlinkItem(view.id);
  const rows = sourceFiles(view);
  if (rows.length === 0) return null;
  return (
    <section aria-label="Webhook source files" className="space-y-2">
      {rows.map(({ source, files }) => (
        <div key={source.id} className="flex flex-wrap items-center gap-3 rounded-xl border bg-card px-4 py-3 text-sm">
          <div className="min-w-0">
            <div className="text-xs text-muted-foreground">From the webhook source {source.name}</div>
            <button type="button" className="font-medium hover:underline" onClick={() => onNavigate(files)}>
              {source.name} files
            </button>
            <div className="text-xs text-muted-foreground">Compacted events and saved mail attachments, where the source keeps them.</div>
          </div>
          {view.admin && (
            <Button size="sm" variant="ghost" className="ml-auto" onClick={() => unlink.mutate({ kind: "webhook_source", item: source.id })}>
              Unlink the source
            </Button>
          )}
        </div>
      ))}
    </section>
  );
}
