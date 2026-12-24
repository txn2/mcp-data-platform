import { useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { ArrowLeft, ArrowRight, FileDown, LayoutGrid, Presentation } from "lucide-react";
import { Button, IconButton } from "@/components/ui/button";
import { ProgressBar } from "@/components/ui/job";
import { Note } from "@/components/ui/say";
import { DECK_FRAME_ATTR, deckMoveMessage, isSlideDeck, overviewMessage, type DeckMove } from "@/lib/deck";
import { downloadPdf } from "@/lib/pdfExport";
import { withEmbedPolicy, withVideoCards } from "@/lib/videoCards";
import { useFrameOpener, withAssetLinks } from "@/lib/assetLinks";
import { withLocalRefs } from "@/lib/localRefs";
import { useAuthStore } from "@/stores/auth";
import { ASSET_FRAME_ALLOW, ASSET_FRAME_SANDBOX } from "./assetFrame";
import { withFormQuery } from "./formFrames";
import { DocActionsContext, type DocAction } from "./docActions";

/**
 * Whether this browser lets a page fullscreen an element it holds. Read once
 * per render rather than at module load so a test can set it.
 */
function fullscreenAvailable(): boolean {
  return typeof document !== "undefined" && document.fullscreenEnabled === true;
}

interface Props {
  content: string;
  /**
   * Where the document's controls render when the page has a row for them
   * (#1769): the asset page's control row, the share page's header. Without
   * one they render above the frame.
   */
  controlsSlot?: HTMLElement | null;
  /**
   * The document's PDF route (#1983), beside the content route it was read
   * from. Without one there is nothing to export from, and Export PDF is not
   * offered.
   */
  pdfUrl?: string;
}

/**
 * An HTML asset, framed.
 *
 * The document is handed to the frame as `srcdoc` rather than through a blob:
 * URL. A blob document has no path to resolve against, so a root-relative URL
 * in the artifact (`/portal/vendor/reveal/reveal.js`, the presentation runtime
 * the platform serves, #1767) named nothing at all; an srcdoc document resolves
 * such a URL against the page that framed it, which is the origin the artifact
 * was saved to. The sandbox is ASSET_FRAME_SANDBOX: `allow-scripts` without
 * `allow-same-origin`, so the artifact's script runs in an opaque origin with
 * no reach into the viewer's origin or storage, and `allow-downloads`, so a
 * download the reader starts goes ahead (#2127). A form the document embeds
 * (mcp:form:<endpoint>, #2177) is framed inside it, sandboxed alike, and its
 * page is handed this page's query string (formFrames.ts).
 *
 * The frame takes the height its page leaves it: both viewers lay the content
 * column out as a flex column, and the frame grows to its end (#1769). Where
 * the page does not, a minimum height keeps the document readable.
 *
 * Present fullscreens the frame from this page and moves focus into it, so a
 * slide deck's keyboard navigation works from the first keystroke. The frame
 * also carries the fullscreen permission, which is what lets a document's own
 * fullscreen request (reveal.js answers the F key with one) succeed inside a
 * sandbox. The control is offered on every HTML asset, because the viewer
 * cannot tell a deck from a dashboard and fullscreening either is harmless.
 *
 * Previous slide, Next slide and All slides ask the runtime to move or to show
 * its grid of every slide, through the message API the runtime listens on by
 * default; they are offered only where the document names the served runtime,
 * since nothing else answers. Export PDF downloads
 * the document printed by the platform's renderer (#1983): its own colors and
 * backgrounds, and for a deck one page per slide at its last build step. A
 * browser's own print would drop the backgrounds unless the reader asked for
 * them, and would give every build step a page.
 *
 * Video (#2069): in the portal the document carries the deployment's embed
 * hosts as its own frame-src and media-src policy, the list the share
 * viewer's header already enforces, so an embed that plays here plays on a
 * share link. A YouTube or Vimeo player, which cannot run in the frame's
 * opaque origin, is drawn as a card (lib/videoCards.ts); its click asks this
 * page to open the video, and only a message from this frame naming a YouTube
 * or Vimeo video id is acted on.
 *
 * Links (#2501): a link the reader clicks to an http:, https: or mailto:
 * address, or a window.open with one, is posted to this page by a handler the
 * document carries, and this page opens it in a new tab (lib/assetLinks.ts).
 * The sandbox is unchanged; the frame still cannot open a window or navigate
 * this page itself.
 */
export function HtmlRenderer({ content, controlsSlot, pdfUrl }: Props) {
  const iframeRef = useRef<HTMLIFrameElement>(null);
  const [canPresent, setCanPresent] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [exportError, setExportError] = useState<string | null>(null);
  const deck = isSlideDeck(content);
  // A form the document embeds is handed this page's query string (#2177).
  const embedHosts = useAuthStore((s) => s.user?.embed_hosts);
  const framed = useMemo(() => {
    const carded = withAssetLinks(withVideoCards(withLocalRefs(withFormQuery(content, true))));
    return embedHosts ? withEmbedPolicy(carded, embedHosts) : carded;
  }, [content, embedHosts]);

  useFrameOpener(iframeRef);

  useEffect(() => {
    setCanPresent(fullscreenAvailable());
  }, []);

  const present = useCallback(() => {
    const frame = iframeRef.current;
    if (!frame) return;
    // A refused request (the browser wants a fresher gesture, or the page is
    // itself framed without permission) is not an error the reader can act on:
    // the frame stays where it was, and focus still moves into it so the
    // keyboard reaches the document.
    void frame.requestFullscreen?.().catch(() => undefined);
    frame.focus();
  }, []);

  const overview = useCallback(() => {
    const frame = iframeRef.current;
    if (!frame) return;
    // The frame's origin is opaque, so the message names no target origin; it
    // carries a method name and nothing else.
    frame.contentWindow?.postMessage(overviewMessage(), "*");
    frame.focus();
  }, []);

  // As for the grid: the message carries a method name and nothing else.
  const turn = (to: DeckMove) => iframeRef.current?.contentWindow?.postMessage(deckMoveMessage(to), "*");

  const exportPdf = useCallback(() => {
    if (!pdfUrl) return;
    setExporting(true);
    setExportError(null);
    downloadPdf(pdfUrl)
      .catch((err: unknown) => setExportError(err instanceof Error ? err.message : "The PDF could not be made."))
      .finally(() => setExporting(false));
  }, [pdfUrl]);

  // A page that takes the document's controls as data (the asset page on a
  // phone, #2601) is handed them, and they render nowhere here.
  const register = useContext(DocActionsContext);
  const actions = useMemo<DocAction[]>(() => {
    const out: DocAction[] = [];
    if (canPresent) out.push({ id: "present", label: "Present", icon: Presentation, onSelect: present });
    if (deck) out.push({ id: "slides", label: "All slides", icon: LayoutGrid, onSelect: overview });
    if (pdfUrl) out.push({ id: "export-pdf", label: exporting ? "Making the PDF…" : "Export PDF", icon: FileDown, onSelect: exportPdf, disabled: exporting });
    return out;
  }, [canPresent, deck, pdfUrl, exporting, present, overview, exportPdf]);
  useEffect(() => {
    if (!register) return;
    register(actions);
    return () => register([]);
  }, [register, actions]);

  const controls = !register && (canPresent || pdfUrl) && (
    <>
      {canPresent && <Button type="button" variant="outline" onClick={present} title="Show this document fullscreen, with the keyboard focused on it"><Presentation aria-hidden />Present</Button>}
      {pdfUrl && <Button type="button" variant="outline" disabled={exporting} onClick={exportPdf} title={deck ? "Download a PDF with one page per slide, in the deck's own colors" : "Download this document as a PDF, as it looks on screen"}><FileDown aria-hidden />Export PDF</Button>}
    </>
  );

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      {placeControls(controls, controlsSlot)}
      <ExportSaid exporting={exporting} error={exportError} onRetry={exportPdf} />
      {/* A phone has no room for the row: a swipe turns the slides there. */}
      {deck && !register && (
        <div role="group" aria-label="Slides" className="flex flex-wrap items-center gap-1">
          <IconButton label="Previous slide" onClick={() => turn("prev")}><ArrowLeft aria-hidden /></IconButton>
          <IconButton label="Next slide" onClick={() => turn("next")}><ArrowRight aria-hidden /></IconButton>
          <Button type="button" variant="ghost" onClick={overview}><LayoutGrid aria-hidden />All slides</Button>
        </div>
      )}
      <iframe
        ref={iframeRef}
        sandbox={ASSET_FRAME_SANDBOX}
        allow={ASSET_FRAME_ALLOW}
        srcDoc={framed}
        {...(deck ? { [DECK_FRAME_ATTR]: "" } : {})}
        className="min-h-[60vh] w-full min-w-0 flex-1 rounded-lg border border-border max-lg:group-has-[[data-item-panel]>*]/page:min-h-48"
        title="HTML Preview"
      />
    </div>
  );
}

/** How the PDF is coming along, above the page it is made of. */
function ExportSaid({ exporting, error, onRetry }: { exporting: boolean; error: string | null; onRetry: () => void }) {
  if (exporting) return <div role="status"><Note>Making the PDF. This can take a minute.<ProgressBar share={null} label="Making the PDF" className="mt-2" /></Note></div>;
  if (!error) return null;
  return (
    <Note tone="error" title="The PDF could not be made.">
      {error}
      <div className="mt-2"><Button type="button" variant="outline" onClick={onRetry}>Try again</Button></div>
    </Note>
  );
}

/** The controls in the page's slot when it has one, above the frame otherwise. */
function placeControls(controls: ReactNode, slot: HTMLElement | null | undefined): ReactNode {
  if (!controls) return null;
  if (slot) return createPortal(controls, slot);
  return <div className="flex flex-wrap justify-end gap-2">{controls}</div>;
}
