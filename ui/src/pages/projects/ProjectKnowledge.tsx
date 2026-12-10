import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { atLeast, useAddProjectPage, useProjectKnowledge, useProjectPage, type ProjectPage, type ProjectView } from "@/api/portal/hooks/projects";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { KnowledgePageForm } from "@/pages/knowledge-pages/parts/KnowledgePageForm";
import { errorText, formatDate } from "./projectFormat";

// ProjectKnowledge is a project's own knowledge pages (#2892): the brief
// first, then every page made for the project. They are knowledge pages like
// any other, read only by people who can open the project, and found by the
// platform's search and by agents through manage_project.
export function ProjectKnowledge({
  view,
  page,
  editing = false,
  onNavigate,
}: {
  view: ProjectView;
  page: string;
  /** The open page is in the knowledge editor, inside the project (#2991). */
  editing?: boolean;
  onNavigate: (path: string) => void;
}) {
  const pages = useProjectKnowledge(view.id);
  const list = pagesOf(pages.data);
  const open = page || firstPage(list);
  const [adding, setAdding] = useState(false);
  const base = `/projects/${encodeURIComponent(view.id)}/knowledge`;
  const pageAt = (id: string) => `${base}/${encodeURIComponent(id)}`;
  const canEdit = atLeast(view, "member");

  return (
    <div className="grid gap-4 md:grid-cols-[260px_minmax(0,1fr)]">
      <nav aria-label="Project pages" className="space-y-1 rounded-xl border bg-card p-2">
        {list.map((p) => (
          <PageLink key={p.id} title={p.title} current={p.id === open} onOpen={() => onNavigate(`${base}/${encodeURIComponent(p.id)}`)} />
        ))}
        {pages.isLoading && <p className="px-3 py-2 text-sm text-muted-foreground">Loading…</p>}
        {canEdit && (
          <Button variant="ghost" size="sm" className="w-full justify-start" onClick={() => setAdding(true)}>
            New page
          </Button>
        )}
      </nav>
      <article className="min-w-0 rounded-xl border bg-card px-6 py-5">
        <PageArea view={view} open={open} editing={editing} empty={!pages.isLoading && list.length === 0} onNavigate={onNavigate} />
      </article>
      {adding && <NewPageDialog project={view.id} onClose={() => setAdding(false)} onCreated={(id) => onNavigate(`${pageAt(id)}/edit`)} />}
    </div>
  );
}

/** pagesOf is the project's pages, none while they load. */
function pagesOf(data: { pages: ProjectPage[] } | undefined): ProjectPage[] {
  return data?.pages ?? [];
}

/** firstPage is the page a tab opens on when the address names none: the brief. */
function firstPage(list: ProjectPage[]): string {
  return list[0]?.id ?? "";
}

/** PageArea is the open page: read, or in the knowledge editor in place (#2991). */
function PageArea({ view, open, editing, empty, onNavigate }: { view: ProjectView; open: string; editing: boolean; empty: boolean; onNavigate: (path: string) => void }) {
  const read = useProjectPage(view.id, open);
  const queries = useQueryClient();
  const pageAt = `/projects/${encodeURIComponent(view.id)}/knowledge/${encodeURIComponent(open)}`;
  if (editing && open && atLeast(view, "member")) {
    // The platform's knowledge editor: the project's header and tabs stay on
    // screen, and saving returns to reading the page.
    return (
      <KnowledgePageForm
        key={open}
        id={open}
        onDone={() => {
          void queries.invalidateQueries({ queryKey: ["projects", view.id] });
          onNavigate(pageAt);
        }}
      />
    );
  }
  return <PageBody read={read} empty={empty} canEdit={atLeast(view, "member")} onEdit={() => onNavigate(`${pageAt}/edit`)} onNavigate={onNavigate} />;
}

function PageLink({ title, current, onOpen }: { title: string; current: boolean; onOpen: () => void }) {
  return (
    <button
      type="button"
      aria-current={current ? "page" : undefined}
      className={`block w-full truncate rounded-md px-3 py-2 text-left text-sm ${current ? "bg-muted font-medium" : "hover:bg-muted/60"}`}
      onClick={onOpen}
    >
      {title}
    </button>
  );
}

function PageBody({
  read,
  empty,
  canEdit,
  onEdit,
  onNavigate,
}: {
  read: { data?: ProjectPage; error: Error | null };
  empty: boolean;
  canEdit: boolean;
  onEdit: () => void;
  onNavigate: (path: string) => void;
}) {
  const { data: page, error } = read;
  if (error) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{error.message}</AlertDescription>
      </Alert>
    );
  }
  if (!page) return <p className="text-sm text-muted-foreground">{empty ? "This project has no pages yet." : "Loading…"}</p>;
  return (
    <>
      <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
        <h2 className="text-xl font-semibold">{page.title}</h2>
        <span className="text-xs text-muted-foreground">
          {[page.updated_by, formatDate(page.updated_at)].filter(Boolean).join(" · ")}
          {canEdit && (
            <>
              {" · "}
              <button type="button" className="text-primary hover:underline" onClick={onEdit}>
                Edit
              </button>
            </>
          )}
        </span>
      </div>
      <MarkdownRenderer content={page.body ?? ""} bare onNavigate={onNavigate} />
    </>
  );
}

function NewPageDialog({ project, onClose, onCreated }: { project: string; onClose: () => void; onCreated: (id: string) => void }) {
  const add = useAddProjectPage(project);
  const [title, setTitle] = useState("");
  const [failure, setFailure] = useState<string | null>(null);
  const submit = () =>
    add.mutate(
      { title: title.trim(), body: "" },
      {
        onSuccess: (r) => {
          onClose();
          onCreated(r.id);
        },
        onError: (e) => setFailure(errorText(e, "The page could not be added")),
      },
    );
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>New page</DialogTitle>
          <DialogDescription>Only people who can open this project can read it. It opens in the editor once added.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1">
            <Label htmlFor="page-title">Title</Label>
            <Input
              id="page-title"
              autoFocus
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && title.trim() && submit()}
            />
          </div>
          {failure && (
            <Alert variant="destructive">
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={!title.trim() || add.isPending}>
            Add page
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
