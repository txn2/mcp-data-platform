import { useCallback, useMemo, type MouseEvent, type ReactNode } from "react";
import { ArrowLeft, ExternalLink, House } from "lucide-react";
import { useKnowledgePage } from "@/api/portal/hooks/knowledge-pages";
import { useAsset, useAssetContent } from "@/api/portal/hooks/assets";
import { useResource } from "@/api/resources/hooks";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { ContentRenderer } from "@/components/renderers/ContentRenderer";
import { Button } from "@/components/ui/button";
import { useContentUrl } from "@/lib/useContentUrl";
import { ResourceContent } from "@/pages/resources/parts/ResourceContent";
import { formatDate } from "./projectFormat";

// Links in a project's brief open in place (#3000): a link to a knowledge
// page, an asset or a resource shows that page inside the project, in the
// brief's place, with Back (the page before) and Brief (home). Each page
// opened is one history entry, ?open=<kind>:<id>,... on the project's
// address, so the browser's Back does what Back does and a reload shows the
// same page. Any other portal link opens its page as before, and a link to
// another site opens in a new tab.

export type OpenKind = "knowledge_page" | "asset" | "resource";

/** Opened is one page opened inside the project. */
export interface Opened {
  kind: OpenKind;
  id: string;
}

const KINDS: OpenKind[] = ["knowledge_page", "asset", "resource"];

// ID_SHAPE is the form every knowledge page, asset and resource id takes. An
// id is put into an API path as written, so one read off the address that
// could step out of its route (a "/", a "..") is never opened.
const ID_SHAPE = /^[A-Za-z0-9][A-Za-z0-9_-]*$/;

/** decodedID is the path segment as an id, or null when it is not one. */
function decodedID(segment: string): string | null {
  try {
    const id = decodeURIComponent(segment);
    return ID_SHAPE.test(id) ? id : null;
  } catch {
    return null;
  }
}

/**
 * inPlaceTarget is the page a portal address opens in place, or null for an
 * address that opens as it always has: the knowledge page, asset and resource
 * routes, with or without the /portal prefix, and nothing under them.
 */
export function inPlaceTarget(path: string): Opened | null {
  let p = path.split(/[?#]/)[0] ?? "";
  if (p.startsWith("/portal/")) p = p.slice("/portal".length);
  const m = /^\/(knowledge\/pages|assets|resources)\/([^/]+)$/.exec(p);
  if (!m) return null;
  const id = decodedID(m[2]!);
  if (!id || (m[1] === "resources" && id === "lib")) return null;
  const kind: OpenKind = m[1] === "knowledge/pages" ? "knowledge_page" : m[1] === "assets" ? "asset" : "resource";
  return { kind, id };
}

/** readTrail is the pages opened inside the project, read off its address. */
export function readTrail(location: string): Opened[] {
  const q = location.split("?")[1]?.split("#")[0] ?? "";
  const raw = new URLSearchParams(q).get("open");
  if (!raw) return [];
  const out: Opened[] = [];
  for (const part of raw.split(",")) {
    const at = part.indexOf(":");
    const kind = part.slice(0, at) as OpenKind;
    const id = part.slice(at + 1);
    if (at > 0 && ID_SHAPE.test(id) && KINDS.includes(kind)) out.push({ kind, id });
  }
  return out;
}

/** trailPath is the project's address with these pages opened. */
export function trailPath(base: string, trail: Opened[]): string {
  if (trail.length === 0) return base;
  return `${base}?${new URLSearchParams({ open: trail.map((o) => `${o.kind}:${o.id}`).join(",") })}`;
}

/** fullPage is where an opened page has its own page in the portal. */
function fullPage(o: Opened): { label: string; path: string } {
  const id = encodeURIComponent(o.id);
  if (o.kind === "knowledge_page") return { label: "Open in Knowledge", path: `/knowledge/pages/${id}` };
  if (o.kind === "asset") return { label: "Open in Assets", path: `/assets/${id}` };
  return { label: "Open in Resources", path: `/resources/${id}` };
}

type Nav = (path: string) => void;

/**
 * useInPlace is the trail of pages opened inside the project and the moves
 * through it. follow is the navigator a brief's or an opened page's links
 * use: a page that opens in place is opened, anything else navigates.
 */
export function useInPlace(base: string, location: string, onNavigate: Nav) {
  const trail = useMemo(() => readTrail(location), [location]);
  const go = useCallback(
    (next: Opened[]) => {
      const target = trailPath(base, next);
      const state = window.history.state as { appNav?: boolean; from?: string } | null;
      // The entry before this one is where Back goes: return to it, so the
      // page's Back and the browser's are one move.
      if (next.length < trail.length && state?.appNav && state.from === target) {
        window.history.back();
        return;
      }
      onNavigate(target);
    },
    [base, trail.length, onNavigate],
  );
  const open = useCallback((o: Opened) => go([...trail, o]), [go, trail]);
  const follow = useCallback(
    (path: string) => {
      const target = inPlaceTarget(path);
      if (target) open(target);
      else onNavigate(path);
    },
    [open, onNavigate],
  );
  return {
    trail,
    open,
    follow,
    back: () => go(trail.slice(0, -1)),
    home: () => onNavigate(base),
    to: (n: number) => onNavigate(trailPath(base, trail.slice(0, n))),
  };
}

/**
 * openInPlaceOnClick catches a click on a plain link in rendered markdown to
 * a page that opens in place (a link written as an address rather than a
 * reference), so it opens in place too. A modified click is the browser's.
 */
export function openInPlaceOnClick(open: (o: Opened) => void) {
  return (e: MouseEvent<HTMLElement>) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const target = linkTarget(e.target as Element);
    if (!target) return;
    e.preventDefault();
    open(target);
  };
}

/** linkTarget is the page a clicked same-tab link to this portal opens in place, if any. */
function linkTarget(el: Element): Opened | null {
  const a = el.closest?.("a[href]");
  if (!(a instanceof HTMLAnchorElement) || a.target === "_blank") return null;
  try {
    const url = new URL(a.getAttribute("href") ?? "", window.location.origin);
    return url.origin === window.location.origin ? inPlaceTarget(url.pathname) : null;
  } catch {
    return null;
  }
}

/** The class that marks a link to another site, which opens in a new tab. */
export const MARK_EXTERNAL = "[&_a[target=_blank]]:after:content-['_↗']";

/** OpenedInPlace is the page opened inside the project, with the way back. */
export function OpenedInPlace({
  trail,
  onBack,
  onHome,
  onTo,
  follow,
  open,
  onNavigate,
}: {
  trail: Opened[];
  onBack: () => void;
  onHome: () => void;
  onTo: (n: number) => void;
  follow: Nav;
  open: (o: Opened) => void;
  onNavigate: Nav;
}) {
  const current = trail[trail.length - 1]!;
  const page = fullPage(current);
  return (
    <section aria-label="Opened inside the project" className="overflow-hidden rounded-xl border bg-card">
      <div className="flex flex-wrap items-center gap-1.5 border-b px-3 py-2">
        <Button variant="ghost" size="sm" onClick={onBack}>
          <ArrowLeft className="size-4" aria-hidden />
          Back
        </Button>
        <Button variant="ghost" size="sm" onClick={onHome}>
          <House className="size-4" aria-hidden />
          Brief
        </Button>
        <nav aria-label="Pages opened" className="ml-1.5 flex flex-wrap items-center gap-1 text-[13px]">
          <button type="button" className="text-primary hover:underline" onClick={onHome}>
            Brief
          </button>
          {trail.map((o, i) => (
            <span key={`${i}:${o.kind}:${o.id}`} className="flex items-center gap-1">
              <span aria-hidden="true" className="text-muted-foreground">
                ›
              </span>
              {i === trail.length - 1 ? (
                <span aria-current="page">
                  <OpenedTitle o={o} />
                </span>
              ) : (
                <button type="button" className="text-primary hover:underline" onClick={() => onTo(i + 1)}>
                  <OpenedTitle o={o} />
                </button>
              )}
            </span>
          ))}
        </nav>
        <button type="button" className="ml-auto inline-flex items-center gap-1 text-[13px] text-primary hover:underline" onClick={() => onNavigate(page.path)}>
          {page.label}
          <ExternalLink className="size-3.5" aria-hidden />
        </button>
      </div>
      <div className="px-5 py-4">
        <OpenedBody key={`${current.kind}:${current.id}`} o={current} follow={follow} open={open} />
      </div>
    </section>
  );
}

/** resourceName is a resource's name as the portal shows it. */
function resourceName(r: { display_name: string; filename: string } | undefined): string | undefined {
  return r ? r.display_name || r.filename : undefined;
}

/** OpenedTitle is an opened page's name, as the trail shows it. */
function OpenedTitle({ o }: { o: Opened }) {
  const page = useKnowledgePage(o.kind === "knowledge_page" ? o.id : null);
  const asset = useAsset(o.kind === "asset" ? o.id : "");
  const res = useResource(o.kind === "resource" ? o.id : "");
  return <>{page.data?.title ?? asset.data?.name ?? resourceName(res.data) ?? "…"}</>;
}

function OpenedBody({ o, follow, open }: { o: Opened; follow: Nav; open: (o: Opened) => void }) {
  if (o.kind === "knowledge_page") return <OpenedKnowledgePage id={o.id} follow={follow} open={open} />;
  if (o.kind === "asset") return <OpenedAsset id={o.id} />;
  return <OpenedResource id={o.id} />;
}

function Unopened() {
  return <p className="text-sm text-muted-foreground">You cannot open this page, or it no longer exists.</p>;
}

function Loading() {
  return <p className="text-sm text-muted-foreground">Loading…</p>;
}

function Heading({ title, meta }: { title: string; meta: (string | undefined)[] }) {
  return (
    <>
      <h2 className="mb-1 text-xl font-semibold">{title}</h2>
      <p className="mb-3 text-xs text-muted-foreground">{meta.filter(Boolean).join(" · ")}</p>
    </>
  );
}

function OpenedKnowledgePage({ id, follow, open }: { id: string; follow: Nav; open: (o: Opened) => void }) {
  const { data, isLoading } = useKnowledgePage(id);
  if (isLoading) return <Loading />;
  if (!data) return <Unopened />;
  return (
    <article>
      <Heading title={data.title} meta={[data.updated_by, formatDate(data.updated_at), `version ${data.current_version}`]} />
      <Linked open={open}>
        <MarkdownRenderer content={data.body} bare onNavigate={follow} />
      </Linked>
    </article>
  );
}

function OpenedAsset({ id }: { id: string }) {
  const { data: asset, isLoading } = useAsset(id);
  const { data: content } = useAssetContent(id, asset);
  const url = `/api/v1/portal/assets/${encodeURIComponent(id)}/content`;
  const media = useContentUrl(url, !!asset);
  if (isLoading) return <Loading />;
  if (!asset || asset.deleted_at) return <Unopened />;
  return (
    <div className="flex flex-wrap gap-5">
      <div className="min-w-0 flex-[2_1_420px]">
        <Heading title={asset.name} meta={[asset.content_type, asset.owner_email, formatDate(asset.updated_at)]} />
        <ContentRenderer contentType={asset.content_type} content={content} fileName={asset.name} contentUrl={media.src || url} sizeBytes={asset.size_bytes} />
      </div>
      <p className="flex-[1_1_220px] text-[13px] text-muted-foreground">Comments, versions and sharing stay on the asset&apos;s page.</p>
    </div>
  );
}

function OpenedResource({ id }: { id: string }) {
  const { data: resource, isLoading } = useResource(id);
  if (isLoading) return <Loading />;
  if (!resource) return <Unopened />;
  return (
    <div>
      <Heading title={resourceName(resource)!} meta={[resource.mime_type, resource.uploader_email, formatDate(resource.updated_at)]} />
      <ResourceContent resource={resource} />
    </div>
  );
}

/** Linked is rendered markdown whose plain links to a page that opens in place open there. */
export function Linked({ open, children, className = "" }: { open: (o: Opened) => void; children: ReactNode; className?: string }) {
  return (
    // The click is caught from the links inside, which are the controls; the
    // wrapper itself is not one.
    <div className={`text-sm ${MARK_EXTERNAL} ${className}`} onClick={openInPlaceOnClick(open)}>
      {children}
    </div>
  );
}
