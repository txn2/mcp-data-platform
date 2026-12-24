import { lazy, Suspense, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { createRoot } from "react-dom/client";
import { ErrorBoundary } from "./components/ErrorBoundary";
import { Button } from "./components/ui/button";
import { DownloadLink, TooLargeToShow, ViewerIn, ViewerOpening, ViewerSays } from "./components/ui/viewer";
import { ContentRenderer } from "./components/renderers/ContentRenderer";
import { resolveRenderer } from "./components/renderers/registry";
import { AssetLinkContext, contentAssetLinks, portalAssetHref, type AssetLinkFollower } from "./lib/assetLinks";

// The markdown viewer is behind the same lazy boundary the other families use,
// so the entry chunk this page always loads carries React and the registry and
// nothing family-specific.
const MarkdownRenderer = lazy(() =>
  import("./components/renderers/MarkdownRenderer").then((m) => ({ default: m.MarkdownRenderer })),
);

const PlainText = lazy(() => import("./components/renderers/PlainText").then((m) => ({ default: m.PlainText })));

// The standalone download (#2530) is offered for an HTML or JSX asset only,
// so it loads behind its own boundary: the entry chunk stays React and the
// registry.
const StandaloneDownloadButton = lazy(() =>
  import("./components/StandaloneDownload").then((m) => ({ default: m.DownloadButton })),
);

/** Whether a shared asset downloads as a standalone file. */
function downloadsStandalone(contentType: string, name?: string): boolean {
  const kind = resolveRenderer({ contentType, fileName: name }).kind;
  return kind === "html" || kind === "jsx";
}

/**
 * The share page's Download for an HTML or JSX asset: one file that opens with
 * the network off, beside the renderer's own controls.
 */
function ShareDownload({ downloadURL, name, contentType, slot }: {
  downloadURL: string;
  name: string;
  contentType: string;
  slot: HTMLElement | null;
}) {
  const button = (
    <Suspense fallback={null}>
      <StandaloneDownloadButton contentUrl={downloadURL} name={name} contentType={contentType} size="sm" />
    </Suspense>
  );
  return slot ? createPortal(button, slot) : button;
}

/**
 * Shown when the renderer fails to arrive. The page around it still carries
 * the asset's name and description, so this says what is missing rather than
 * replacing the page with an error.
 */
const ViewerFailed = () => (
  <ViewerSays error title="The preview could not be loaded" actions={<Button type="button" onClick={() => window.location.reload()}>Try again</Button>}>
    Your connection may have dropped. The file itself was not changed.
  </ViewerSays>
);

/**
 * Every mount goes through this: the renderers arrive on demand, and a chunk
 * that does not arrive would otherwise take the whole page down with it —
 * including the metadata and download link the reader can still use.
 */
function guarded(children: ReactNode): ReactNode {
  return (
    <ErrorBoundary fallback={<ViewerFailed />}>
      <Suspense fallback={<ViewerOpening />}>{children}</Suspense>
    </ErrorBoundary>
  );
}

/** What the source toggle names each family's source, for the families that have one. */
const SOURCE_LABELS: Partial<Record<string, string>> = {
  markdown: "View Markdown",
  graphviz: "View DOT",
  vegalite: "View Spec",
  d2: "View D2",
  excalidraw: "View Scene",
  lottie: "View JSON",
};

/**
 * A family whose drawing is made from a readable source -- Markdown, a DOT
 * graph, a Vega-Lite spec -- with that source one toggle away, as the asset
 * page has it.
 */
function WithSourceToggle({ label, content, name, children }: { label: string; content: string; name?: string; children: ReactNode }) {
  const [showSource, setShowSource] = useState(false);
  return (
    <>
      <div className="mb-2 flex justify-end">
        <Button type="button" variant="outline" onClick={() => setShowSource(!showSource)}>
          {showSource ? "View Rendered" : label}
        </Button>
      </div>
      {showSource
        ? guarded(<PlainText text={content} fileName={name} />)
        : guarded(children)}
    </>
  );
}

function TooLargeMessage({ sizeBytes, downloadURL, name, contentType }: { sizeBytes: number; downloadURL?: string; name?: string; contentType?: string }) {
  const type = contentType ?? "";
  const download = downloadURL && (downloadsStandalone(type, name)
    ? <ShareDownload downloadURL={downloadURL} name={name ?? "document"} contentType={type} slot={null} />
    : <DownloadLink url={downloadURL} name={name} />);
  return <TooLargeToShow size={sizeBytes} limit={resolveRenderer({ contentType: type, fileName: name }).inlineLimit ?? 0} actions={download} />;
}

// Read content from embedded JSON (injected by Go template).
//
// `serveFromURL` marks a binary asset the page must load from the raw content
// endpoint: the payload below is a JSON string, which cannot carry arbitrary
// bytes, so images, audio, video and PDFs arrive as a URL and nothing else.
const dataEl = document.getElementById("content-data");
if (dataEl) {
  const { contentType, content, name, tooLarge, sizeBytes, downloadURL, contentURL, serveFromURL } =
    JSON.parse(dataEl.textContent!);
  const root = document.getElementById("content-root");
  if (root) {
    if (tooLarge) {
      createRoot(root).render(
        <TooLargeMessage sizeBytes={sizeBytes || 0} downloadURL={downloadURL} name={name} contentType={contentType} />,
      );
    } else {
      const entry = resolveRenderer({
        contentType,
        fileName: name,
        content: serveFromURL ? undefined : content,
      });
      const viewer = entry.kind === "markdown"
        ? <MarkdownRenderer content={content} fileName={name} />
        : (
            <ContentRenderer
              contentType={contentType}
              content={serveFromURL ? undefined : content}
              fileName={name}
              contentUrl={contentURL || downloadURL}
              sizeBytes={sizeBytes}
              controlsSlot={document.getElementById("content-actions")}
            />
          );
      const sourceLabel = serveFromURL ? undefined : SOURCE_LABELS[entry.kind];
      const download = downloadURL && downloadsStandalone(contentType, name)
        ? <ShareDownload downloadURL={downloadURL} name={name} contentType={contentType} slot={document.getElementById("content-actions")} />
        : null;
      createRoot(root).render(
        <AssetLinkContext.Provider value={shareLinkFollower(serveFromURL ? "" : content)}>
          <ViewerIn download="viewer">
            {sourceLabel
              ? <WithSourceToggle label={sourceLabel} content={content} name={name}>{viewer}</WithSourceToggle>
              : guarded(viewer)}
          </ViewerIn>
          {download}
        </AssetLinkContext.Provider>,
      );
    }
  }
}

/**
 * Links between assets on a share page (#2432). A link leads to the target's
 * portal page, which requires signing in like any portal page: sharing this
 * asset makes no other asset public. With no route to ask, a link from the
 * asset's frame is followed only to an id the content this page loaded links.
 */
function shareLinkFollower(content: string | undefined): AssetLinkFollower {
  return {
    links: contentAssetLinks(typeof content === "string" ? content : ""),
    open: (id) => window.location.assign(portalAssetHref(id)),
  };
}

// Expose MarkdownRenderer for pages that need to render multiple markdown blocks
// (e.g., public collection viewer with collection + section descriptions).
// Uses the exact same React component as the single-asset viewer.
type MarkdownHost = Window & {
  renderMarkdown?: (element: HTMLElement, content: string) => void;
  /** Blocks the host page queued before this bundle finished loading. */
  __pendingMarkdown?: [HTMLElement, string][];
};

function renderMarkdown(element: HTMLElement, content: string) {
  createRoot(element).render(guarded(<MarkdownRenderer content={content} bare />));
}

const host = window as MarkdownHost;
host.renderMarkdown = renderMarkdown;

// This bundle is loaded as a module, so it runs after the host page's inline
// script whatever order the tags are in. The collection viewer therefore
// queues its descriptions instead of calling renderMarkdown directly; drain
// what it left.
const pending = host.__pendingMarkdown;
host.__pendingMarkdown = undefined;
if (pending) {
  for (const [element, content] of pending) {
    renderMarkdown(element, content);
  }
}

// Bridge data-theme attribute to .dark class for Tailwind's dark: variant.
// The public viewer template already toggles .dark in its own applyTheme(),
// but this observer is a defensive fallback for any host page that sets
// data-theme without also toggling the class (e.g. third-party embeds).
function syncDarkClass() {
  const dark =
    document.documentElement.getAttribute("data-theme") === "dark";
  document.documentElement.classList.toggle("dark", dark);
}
syncDarkClass();
new MutationObserver(syncDarkClass).observe(document.documentElement, {
  attributes: true,
  attributeFilter: ["data-theme"],
});
