import { useState } from "react";
import { atLeast, useAddProjectPage, useProjectKnowledge, useProjectPage, type ProjectPage, type ProjectView } from "@/api/portal/hooks/projects";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { errorText, formatDate } from "./projectFormat";

// ProjectKnowledge is a project's own knowledge pages (#2892): the brief
// first, then every page made for the project. They are knowledge pages like
// any other, read only by people who can open the project, and found by the
// platform's search and by agents through manage_project.
export function ProjectKnowledge({ view, page, onNavigate }: { view: ProjectView; page: string; onNavigate: (path: string) => void }) {
  const pages = useProjectKnowledge(view.id);
  const list = pages.data?.pages ?? [];
  const open = page || list[0]?.id || "";
  const read = useProjectPage(view.id, open);
  const [adding, setAdding] = useState(false);
  const base = `/projects/${encodeURIComponent(view.id)}/knowledge`;

  return (
    <div className="grid gap-4 md:grid-cols-[260px_minmax(0,1fr)]">
      <nav aria-label="Project pages" className="space-y-1 rounded-xl border bg-card p-2">
        {list.map((p) => (
          <PageLink key={p.id} title={p.title} current={p.id === open} onOpen={() => onNavigate(`${base}/${encodeURIComponent(p.id)}`)} />
        ))}
        {pages.isLoading && <p className="px-3 py-2 text-sm text-muted-foreground">Loading…</p>}
        {atLeast(view, "member") && (
          <Button variant="ghost" size="sm" className="w-full justify-start" onClick={() => setAdding(true)}>
            New page
          </Button>
        )}
      </nav>
      <article className="min-w-0 rounded-xl border bg-card px-6 py-5">
        <PageBody page={read.data} error={read.error} empty={list.length === 0 && !pages.isLoading} canEdit={atLeast(view, "member")} onNavigate={onNavigate} />
      </article>
      {adding && <NewPageDialog project={view.id} onClose={() => setAdding(false)} onCreated={(id) => onNavigate(`${base}/${encodeURIComponent(id)}`)} />}
    </div>
  );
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
  page,
  error,
  empty,
  canEdit,
  onNavigate,
}: {
  page: ProjectPage | undefined;
  error: Error | null;
  empty: boolean;
  canEdit: boolean;
  onNavigate: (path: string) => void;
}) {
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
              <button type="button" className="text-primary hover:underline" onClick={() => onNavigate(`/knowledge/pages/${encodeURIComponent(page.id)}`)}>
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
  const [body, setBody] = useState("");
  const [failure, setFailure] = useState<string | null>(null);
  const submit = () =>
    add.mutate(
      { title: title.trim(), body },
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
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>New page</DialogTitle>
          <DialogDescription>Only people who can open this project can read it.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1">
            <Label htmlFor="page-title">Title</Label>
            <Input id="page-title" value={title} onChange={(e) => setTitle(e.target.value)} />
          </div>
          <div className="space-y-1">
            <Label htmlFor="page-body">Page</Label>
            <Textarea id="page-body" rows={12} value={body} onChange={(e) => setBody(e.target.value)} placeholder="Markdown" />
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
