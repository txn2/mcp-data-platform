import { useMemo, useState } from "react";
import { ApiError } from "@/api/portal/client";
import { useArrangePages, type PageArrangement } from "@/api/portal/hooks/projectPages";
import { atLeast, useProjectKnowledge, useProjectPage, useUnlinkItem, type ProjectItem, type ProjectPage, type ProjectView } from "@/api/portal/hooks/projects";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { useInPlace, type InPlace } from "./inPlace";
import { NewPageDialog } from "./NewPageDialog";
import { CannotOpen, OpenedInPlace, OpenedKnowledgePage, PageEditor, PageText, PageTitle, UNOPENED } from "./OpenedInPlace";
import type { Arranging } from "./LinkedPages";
import { PageList } from "./PageList";
import { formatDate } from "./projectFormat";

type Nav = (path: string) => void;

// ProjectKnowledge is a project's knowledge (#2892, #3048): its own pages,
// the brief first, and the knowledge pages linked to it, beside the page
// being read. The project's pages are knowledge pages like any other, read
// only by people who can open the project, and found by the platform's search
// and by agents through manage_project. A link in a page opens in the reading
// area, as a link in the brief does on the Overview.
export function ProjectKnowledge({
  view,
  page,
  location = "",
  editing = false,
  onNavigate,
}: {
  view: ProjectView;
  page: string;
  location?: string;
  /** The open page is in the knowledge editor, inside the project (#2991). */
  editing?: boolean;
  onNavigate: Nav;
}) {
  const pages = useProjectKnowledge(view.id);
  const own = pages.data?.pages ?? [];
  const linked = linkedPages(view, own);
  const start = page || firstOf(own);
  const [adding, setAdding] = useState(false);
  const base = `/projects/${encodeURIComponent(view.id)}/knowledge`;
  const pageAt = (id: string) => addressOf(base, id);
  const place = useInPlace(pageAt(page), location, onNavigate);
  const arranging = useArranging(view);

  return (
    <div className="grid gap-4 md:grid-cols-[270px_minmax(0,1fr)] md:items-start">
      <PageList
        pages={own}
        linked={linked}
        current={reading(place, start)}
        loading={pages.isLoading}
        onOpen={(id) => onNavigate(pageAt(id))}
        onNew={atLeast(view, "member") ? () => setAdding(true) : undefined}
        arrangement={arranging.arrangement}
        arranging={arranging.lead}
      />
      <div className="min-w-0">
        {place.trail.length > 0 ? (
          <OpenedInPlace view={view} place={place} home={titleOf(start, own, linked, pages.isLoading)} onNavigate={onNavigate} />
        ) : (
          <StartPage
            view={view}
            id={start}
            linked={linked.some((it) => it.id === start)}
            editing={editing}
            empty={!pages.isLoading && own.length === 0}
            follow={place.follow}
            onNavigate={onNavigate}
          />
        )}
      </div>
      {adding && <NewPageDialog project={view.id} pages={own} onClose={() => setAdding(false)} onCreated={(id) => onNavigate(`${pageAt(id)}/edit`)} />}
    </div>
  );
}

/** useArranging is how the project's linked pages are listed and, for a lead, the calls that change it (#3145). */
function useArranging(view: ProjectView): { arrangement: PageArrangement; lead?: Arranging } {
  const arrange = useArrangePages(view.id);
  const unlink = useUnlinkItem(view.id);
  const arrangement = useMemo(() => ({ order: view.page_order ?? [], pinned: view.pinned_page ?? "" }), [view.page_order, view.pinned_page]);
  const lead: Arranging = {
    arrangement,
    onArrange: (a) => arrange.mutate(a),
    onUnlink: (id) => unlink.mutate({ kind: "knowledge_page", item: id }),
  };
  return { arrangement, lead: atLeast(view, "lead") ? lead : undefined };
}

/** addressOf is a page's address on the Knowledge tab at base; "" is the tab itself. */
function addressOf(base: string, id: string): string {
  return id ? `${base}/${encodeURIComponent(id)}` : base;
}

/** firstOf is the page the tab opens on with none in its address: the brief, "" before the project has one. */
function firstOf(own: ProjectPage[]): string {
  return own[0]?.id ?? "";
}

/** linkedPages is the knowledge pages linked to the project that the reader can open and that are not its own. */
function linkedPages(view: ProjectView, own: ProjectPage[]): ProjectItem[] {
  return (view.items.knowledge_page ?? []).filter((it) => !own.some((p) => p.id === it.id));
}

/** reading is the knowledge page on screen: the last one opened, else the one the trail starts from; "" while an asset or a resource is. */
function reading(place: InPlace, start: string): string {
  const last = place.trail[place.trail.length - 1];
  if (!last) return start;
  return last.kind === "knowledge_page" ? last.id : "";
}

/** titleOf is the title of the page a trail starts from, as its way home names it. */
function titleOf(id: string, own: ProjectPage[], linked: ProjectItem[], loading: boolean): string {
  return own.find((p) => p.id === id)?.title ?? linked.find((it) => it.id === id)?.name ?? unnamed(id, loading);
}

/** unnamed is what stands for a start page with no title: the brief of a project that has none yet, else one the reader cannot open. */
function unnamed(id: string, loading: boolean): string {
  if (loading) return "…";
  return id ? UNOPENED : "Brief";
}

/** StartPage is the page chosen from the list or named by the address: read, or in the knowledge editor in place (#2991). */
function StartPage({
  view,
  id,
  linked,
  editing,
  empty,
  follow,
  onNavigate,
}: {
  view: ProjectView;
  id: string;
  linked: boolean;
  editing: boolean;
  empty: boolean;
  follow: Nav;
  onNavigate: Nav;
}) {
  const member = atLeast(view, "member");
  const pageAt = `/projects/${encodeURIComponent(view.id)}/knowledge/${encodeURIComponent(id)}`;
  if (editing && id && member && !linked) return <PageEditor project={view.id} page={id} onDone={() => onNavigate(pageAt)} />;
  return (
    <article className="rounded-xl border bg-card px-6 py-5">
      {linked ? (
        <OpenedKnowledgePage id={id} follow={follow} action={{ label: "Open in Knowledge", run: () => onNavigate(`/knowledge/pages/${encodeURIComponent(id)}`) }} />
      ) : (
        <OwnPage project={view.id} id={id} empty={empty} follow={follow} onEdit={member ? () => onNavigate(`${pageAt}/edit`) : undefined} />
      )}
    </article>
  );
}

/** OwnPage is one of the project's own pages, read through the project. */
function OwnPage({ project, id, empty, follow, onEdit }: { project: string; id: string; empty: boolean; follow: Nav; onEdit?: () => void }) {
  const { data: page, error } = useProjectPage(project, id);
  if (error instanceof ApiError && (error.status === 400 || error.status === 404)) return <CannotOpen />;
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
      <PageTitle title={page.title} meta={[page.updated_by, formatDate(page.updated_at), `version ${page.version}`]} action={onEdit && { label: "Edit", run: onEdit }} />
      <PageText body={page.body ?? ""} follow={follow} />
    </>
  );
}
