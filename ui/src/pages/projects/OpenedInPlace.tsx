import type { ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, ExternalLink, House } from "lucide-react";
import { atLeast, useProjectKnowledge, type ProjectView } from "@/api/portal/hooks/projects";
import { useKnowledgePage } from "@/api/portal/hooks/knowledge-pages";
import { useAsset, useAssetContent } from "@/api/portal/hooks/assets";
import { useResource } from "@/api/resources/hooks";
import { useBodyRefs } from "@/components/knowledge/useBodyRefs";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { ContentRenderer } from "@/components/renderers/ContentRenderer";
import { Button } from "@/components/ui/button";
import { useContentUrl } from "@/lib/useContentUrl";
import { KnowledgePageForm } from "@/pages/knowledge-pages/parts/KnowledgePageForm";
import { ResourceContent } from "@/pages/resources/parts/ResourceContent";
import { followOnClick, type InPlace, type Opened } from "./inPlace";
import { formatDate } from "./projectFormat";

// What a project shows of a page opened inside it (#3000, #3048): the trail
// of pages opened, the way back and home, and the page itself. The Overview
// and the Knowledge tab show the same thing here; inPlace holds the trail.

type Nav = (path: string) => void;

/** The words for a page the reader cannot open, in the trail and in its place. */
export const UNOPENED = "An item you cannot open";

/** fullPage is where an opened page has its own page in the portal. */
function fullPage(o: Opened): { label: string; path: string } {
  const id = encodeURIComponent(o.id);
  if (o.kind === "knowledge_page") return { label: "Open in Knowledge", path: `/knowledge/pages/${id}` };
  if (o.kind === "asset") return { label: "Open in Assets", path: `/assets/${id}` };
  return { label: "Open in Resources", path: `/resources/${id}` };
}

/** resourceName is a resource's name as the portal shows it. */
function resourceName(r: { display_name: string; filename: string } | undefined): string | undefined {
  return r ? r.display_name || r.filename : undefined;
}

/** assetName is an asset's name, or nothing for one that was deleted. */
function assetName(a: { name: string; deleted_at?: string | null } | undefined): string | undefined {
  return a?.deleted_at ? undefined : a?.name;
}

/** idOf is the opened page's id when it is of kind, else "", which asks for nothing. */
const idOf = (o: Opened, kind: Opened["kind"]) => (o.kind === kind ? o.id : "");

/** useOpenedName is an opened page's name, or that it is still loading; neither for one the reader cannot open. */
function useOpenedName(o: Opened): { name?: string; loading: boolean } {
  const page = useKnowledgePage(idOf(o, "knowledge_page") || null);
  const asset = useAsset(idOf(o, "asset"));
  const res = useResource(idOf(o, "resource"));
  return {
    name: page.data?.title ?? assetName(asset.data) ?? resourceName(res.data),
    loading: page.isLoading || asset.isLoading || res.isLoading,
  };
}

/** useEditable reports whether the opened page is one of the project's own the reader may edit. */
function useEditable(view: ProjectView, o: Opened): boolean {
  const member = atLeast(view, "member");
  const pages = useProjectKnowledge(view.id, member && o.kind === "knowledge_page");
  return member && o.kind === "knowledge_page" && !!pages.data?.pages.some((p) => p.id === o.id);
}

/** OpenedInPlace is the page opened inside the project, with the way back. */
export function OpenedInPlace({ view, place, home, onNavigate }: { view: ProjectView; place: InPlace; home: string; onNavigate: Nav }) {
  const current = place.trail[place.trail.length - 1]!;
  const editable = useEditable(view, current);
  if (place.editing && editable) return <PageEditor project={view.id} page={current.id} onDone={place.edited} />;
  return (
    <section aria-label="Opened inside the project" className="overflow-hidden rounded-xl border bg-card">
      <div className="flex flex-wrap items-center gap-1.5 border-b px-3 py-2">
        <Button variant="ghost" size="sm" onClick={place.back}>
          <ArrowLeft className="size-4" aria-hidden />
          Back
        </Button>
        <Button variant="ghost" size="sm" className="max-w-full" onClick={place.home}>
          <House className="size-4" aria-hidden />
          <span className="truncate">{home}</span>
        </Button>
        <nav aria-label="Pages opened" className="ml-1.5 flex flex-wrap items-center gap-1 text-[13px]">
          <button type="button" className="text-left text-primary hover:underline" onClick={place.home}>
            {home}
          </button>
          {place.trail.map((o, i) => (
            <span key={`${i}:${o.kind}:${o.id}`} className="flex items-center gap-1">
              <span aria-hidden="true" className="text-muted-foreground">
                ›
              </span>
              {i === place.trail.length - 1 ? (
                <span aria-current="page">
                  <OpenedTitle o={o} />
                </span>
              ) : (
                <button type="button" className="text-left text-primary hover:underline" onClick={() => place.to(i + 1)}>
                  <OpenedTitle o={o} />
                </button>
              )}
            </span>
          ))}
        </nav>
        <FullPageLink o={current} onNavigate={onNavigate} />
      </div>
      <div className="px-5 py-4">
        <OpenedBody key={`${current.kind}:${current.id}`} o={current} follow={place.follow} action={editable ? { label: "Edit", run: place.edit } : undefined} />
      </div>
    </section>
  );
}

/** FullPageLink opens the page's own page in the portal; nothing for one the reader cannot open. */
function FullPageLink({ o, onNavigate }: { o: Opened; onNavigate: Nav }) {
  if (!useOpenedName(o).name) return null;
  const page = fullPage(o);
  return (
    <button type="button" className="ml-auto inline-flex items-center gap-1 text-[13px] text-primary hover:underline" onClick={() => onNavigate(page.path)}>
      {page.label}
      <ExternalLink className="size-3.5" aria-hidden />
    </button>
  );
}

/** OpenedTitle is an opened page's name, as the trail shows it. */
function OpenedTitle({ o }: { o: Opened }) {
  const { name, loading } = useOpenedName(o);
  return <>{name ?? (loading ? "…" : UNOPENED)}</>;
}

/**
 * PageEditor is one of the project's pages in the platform's knowledge
 * editor, inside the project (#2991): the project's header and tabs stay on
 * screen, and saving returns to reading the page.
 */
export function PageEditor({ project, page, onDone }: { project: string; page: string; onDone: () => void }) {
  const queries = useQueryClient();
  return (
    <KnowledgePageForm
      key={page}
      id={page}
      onDone={() => {
        void queries.invalidateQueries({ queryKey: ["projects", project] });
        onDone();
      }}
    />
  );
}

function OpenedBody({ o, follow, action }: { o: Opened; follow: Nav; action?: PageAction }) {
  if (o.kind === "knowledge_page") return <OpenedKnowledgePage id={o.id} follow={follow} action={action} />;
  if (o.kind === "asset") return <OpenedAsset id={o.id} />;
  return <OpenedResource id={o.id} />;
}

/** CannotOpen says a page cannot be opened, with neither its name nor its id. */
export function CannotOpen() {
  return <p className="text-sm text-muted-foreground">You cannot open this page, or it no longer exists.</p>;
}

function Loading() {
  return <p className="text-sm text-muted-foreground">Loading…</p>;
}

/** PageAction is what the reader may do to the page being read: Edit it, or open it on its own page. */
export interface PageAction {
  label: string;
  run: () => void;
}

/** PageTitle is the title of the page being read, what it is, and the action on it. */
export function PageTitle({ title, meta, action }: { title: string; meta: (string | undefined)[]; action?: PageAction }) {
  return (
    <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
      <h2 className="text-xl font-semibold">{title}</h2>
      <span className="text-xs text-muted-foreground">
        {meta.filter(Boolean).join(" · ")}
        {action && (
          <>
            {" · "}
            <button type="button" className="text-primary hover:underline" onClick={action.run}>
              {action.label}
            </button>
          </>
        )}
      </span>
    </div>
  );
}

/** OpenedKnowledgePage is a knowledge page read by its id, as the main Knowledge section reads it. */
export function OpenedKnowledgePage({ id, follow, action }: { id: string; follow: Nav; action?: PageAction }) {
  const { data, isLoading } = useKnowledgePage(id);
  if (isLoading) return <Loading />;
  if (!data) return <CannotOpen />;
  return (
    <article>
      <PageTitle title={data.title} meta={[data.updated_by, formatDate(data.updated_at), `version ${data.current_version}`]} action={action} />
      <PageText body={data.body} follow={follow} vendor={!!data.vendor_catalog} />
    </article>
  );
}

function OpenedAsset({ id }: { id: string }) {
  const { data: asset, isLoading } = useAsset(id);
  const { data: content } = useAssetContent(id, asset);
  const url = `/api/v1/portal/assets/${encodeURIComponent(id)}/content`;
  const media = useContentUrl(url, !!asset);
  if (isLoading) return <Loading />;
  if (!asset || asset.deleted_at) return <CannotOpen />;
  return (
    <div>
      <PageTitle title={asset.name} meta={[asset.content_type, asset.owner_email, formatDate(asset.updated_at)]} />
      <ContentRenderer contentType={asset.content_type} content={content} fileName={asset.name} contentUrl={media.src || url} sizeBytes={asset.size_bytes} />
      <p className="mt-3 text-[13px] text-muted-foreground">Comments, versions and sharing stay on the asset&apos;s page.</p>
    </div>
  );
}

function OpenedResource({ id }: { id: string }) {
  const { data: resource, isLoading } = useResource(id);
  if (isLoading) return <Loading />;
  if (!resource) return <CannotOpen />;
  return (
    <div>
      <PageTitle title={resourceName(resource)!} meta={[resource.mime_type, resource.uploader_email, formatDate(resource.updated_at)]} />
      <ResourceContent resource={resource} />
    </div>
  );
}

/** The class that marks a link to another site, which opens in a new tab. */
const MARK_EXTERNAL = "[&_a[target=_blank]]:after:content-['_↗']";

/**
 * PageText is the body of a page read inside a project: the brief on the
 * Overview, a page on the Knowledge tab, and every knowledge page opened from
 * either. Its references read as their items' names, and its links go
 * through follow, however they are written.
 */
export function PageText({ body, follow, vendor }: { body: string; follow: Nav; vendor?: boolean }): ReactNode {
  const refs = useBodyRefs(body);
  return (
    // The click is caught from the links inside, which are the controls; the
    // wrapper itself is not one.
    <div className={`text-sm ${MARK_EXTERNAL}`} onClick={followOnClick(follow)}>
      <MarkdownRenderer content={body} refs={refs} bare onNavigate={follow} vendor={vendor} />
    </div>
  );
}
