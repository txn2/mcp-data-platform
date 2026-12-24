import { useCallback, useEffect, useRef, useState } from "react";
import { pdfFailureReason } from "@/lib/pdfPage";
import { loadPdfViewer } from "@/lib/pdfViewer";

/** What the tools read off the open document. */
interface ViewerState {
  page: number;
  pages: number;
  scale: number;
  /** A page is as wide as the box. */
  fitted: boolean;
}

/** The match the reader is at, counted from 1, and how many there are. */
interface MatchState {
  current: number;
  total: number;
}

/** The document has a password. */
export interface PasswordAsked {
  /** One was tried and did not open it. */
  wrong: boolean;
  answer: (password: string) => void;
}

const CLOSED: ViewerState = { page: 0, pages: 0, scale: 1, fitted: true };
const FIT = "page-width";

/**
 * Opens a PDF in a box, with Mozilla's PDF.js rather than the browser's plugin.
 *
 * The plugin honoured the document's `/OpenAction`, so a file exported with
 * "print on open" raised the print dialog at a reader who had asked only to
 * look at it (#1783). PDF.js does not execute document-level actions at all;
 * lib/pdfViewer.ts records why that holds by construction.
 *
 * Two further reductions are made here, both because this is a preview of a
 * file someone else uploaded and not a document the reader owns:
 *
 *   - `annotationMode: ENABLE` instead of the component's default
 *     `ENABLE_FORMS`. Links still render and still work; interactive form
 *     widgets do not render, so there is no form for a `/SubmitForm` action to
 *     act on.
 *   - No `scriptingManager` is passed, so the viewer instantiates none and the
 *     document's JavaScript never runs.
 *
 * External links open in a new tab with `noopener`, so a link in an uploaded
 * document cannot reach back into the portal tab that framed it.
 */
export function usePdf(contentUrl: string, tries: number) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  // The live viewer objects. They are refs rather than state because the
  // tools drive them imperatively and re-rendering must never rebuild them:
  // a second PDFViewer over the same container would paint pages twice.
  const viewerRef = useRef<InstanceType<
    Awaited<ReturnType<typeof loadPdfViewer>>["viewer"]["PDFViewer"]
  > | null>(null);
  const findRef = useRef<{
    dispatch: (query: string, again: boolean, findPrevious: boolean) => void;
  } | null>(null);

  const [state, setState] = useState<ViewerState>(CLOSED);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [asks, setAsks] = useState<PasswordAsked | null>(null);
  const [query, setQuery] = useState("");
  const [matches, setMatches] = useState<MatchState>({ current: 0, total: 0 });

  useEffect(() => {
    const container = containerRef.current;
    if (!container) return;

    // Guards the async setup against a container that unmounted, or a
    // contentUrl that changed, while the chunk and the document were loading.
    let live = true;
    let destroy: (() => void) | null = null;

    setLoading(true);
    setError(null);
    setState(CLOSED);
    setMatches({ current: 0, total: 0 });
    setAsks(null);

    void (async () => {
      try {
        const { pdfjs, viewer: components } = await loadPdfViewer();
        if (!live) return;

        const eventBus = new components.EventBus();
        const linkService = new components.PDFLinkService({
          eventBus,
          externalLinkTarget: components.LinkTarget.BLANK,
          externalLinkRel: "noopener noreferrer nofollow",
        });
        const findController = new components.PDFFindController({ eventBus, linkService });
        const pdfViewer = new components.PDFViewer({
          container,
          eventBus,
          linkService,
          findController,
          annotationMode: pdfjs.AnnotationMode.ENABLE,
        });
        linkService.setViewer(pdfViewer);

        eventBus.on("pagesinit", () => {
          // Page-width is the reading default: a portrait page fills the frame
          // and the reader scrolls, rather than landing on a page scaled to
          // whatever the document declared.
          pdfViewer.currentScaleValue = FIT;
          if (!live) return;
          // PDF.js names its pages once its own words have loaded, which is later.
          container.querySelectorAll(".pdfViewer > .page").forEach((el, i) => el.setAttribute("aria-label", `Page ${i + 1}`));
          setState({
            page: pdfViewer.currentPageNumber,
            pages: pdfViewer.pagesCount,
            scale: pdfViewer.currentScale,
            fitted: true,
          });
          setLoading(false);
        });
        eventBus.on("pagechanging", (e: { pageNumber: number }) => {
          if (live) setState((s) => ({ ...s, page: e.pageNumber }));
        });
        eventBus.on("scalechanging", (e: { scale: number; presetValue?: string }) => {
          if (live) setState((s) => ({ ...s, scale: e.scale, fitted: e.presetValue === FIT }));
        });
        eventBus.on("updatefindmatchescount", (e: { matchesCount: { current: number; total: number } }) => {
          if (live) setMatches({ current: e.matchesCount.current, total: e.matchesCount.total });
        });
        eventBus.on(
          "updatefindcontrolstate",
          (e: { matchesCount: { current: number; total: number }; state: number }) => {
            // FindState.NOT_FOUND still carries a zeroed count, which is what
            // the counter should show rather than the previous query's total.
            if (live) setMatches({ current: e.matchesCount.current, total: e.matchesCount.total });
          },
        );

        const task = pdfjs.getDocument({ url: contentUrl });
        // The document waits here while the reader types its password, so
        // leaving must end the work before it is open too.
        destroy = () => void task.destroy().catch(() => {});
        task.onPassword = (answer: (password: string) => void, why: number) => {
          if (!live) return;
          setLoading(false);
          setAsks({ wrong: why === pdfjs.PasswordResponses.INCORRECT_PASSWORD, answer });
        };
        const doc = await task.promise;
        if (!live) {
          await task.destroy().catch(() => {});
          return;
        }

        setAsks(null);
        pdfViewer.setDocument(doc);
        linkService.setDocument(doc, null);
        viewerRef.current = pdfViewer;
        findRef.current = {
          dispatch: (q: string, again: boolean, findPrevious: boolean) =>
            eventBus.dispatch("find", {
              source: null,
              type: again ? "again" : "",
              query: q,
              caseSensitive: false,
              entireWord: false,
              highlightAll: true,
              findPrevious,
              matchDiacritics: false,
            }),
        };

        destroy = () => {
          // A viewer is torn down by being handed a null document, which is
          // what resets its page views and stops them observing the scroll
          // container; PDF.js's own viewer app does the same. The bundled
          // declaration types the parameter as non-null, which is stricter
          // than the implementation, so the null is cast here rather than the
          // teardown being skipped.
          (pdfViewer.setDocument as (doc: unknown) => void)(null);
          (linkService.setDocument as (doc: unknown) => void)(null);
          void task.destroy().catch(() => {});
        };
      } catch (err) {
        if (live) {
          setError(pdfFailureReason(err));
          setLoading(false);
        }
      }
    })();

    return () => {
      live = false;
      viewerRef.current = null;
      findRef.current = null;
      destroy?.();
    };
  }, [contentUrl, tries]);

  /** A page past either end is the first or the last one. */
  const goTo = useCallback((page: number) => {
    const v = viewerRef.current;
    if (v) v.currentPageNumber = Math.min(Math.max(1, Math.round(page)), v.pagesCount);
  }, []);

  const scaleTo = useCallback((scale: number | "fit") => {
    const v = viewerRef.current;
    if (v) v.currentScaleValue = scale === "fit" ? FIT : String(scale);
  }, []);

  // PDF.js fits a page once, so a box that changes its width asks again.
  const { fitted } = state;
  const ready = state.pages > 0;
  useEffect(() => {
    const el = containerRef.current;
    if (!el || !fitted || !ready || typeof ResizeObserver === "undefined") return;
    let width = el.clientWidth;
    const seen = new ResizeObserver(() => {
      if (el.clientWidth === width) return;
      width = el.clientWidth;
      scaleTo("fit");
    });
    seen.observe(el);
    return () => seen.disconnect();
  }, [fitted, ready, scaleTo]);

  const look = useCallback((words: string) => {
    setQuery(words);
    if (!words) setMatches({ current: 0, total: 0 });
    findRef.current?.dispatch(words, false, false);
  }, []);
  const step = useCallback((by: 1 | -1) => findRef.current?.dispatch(query, true, by === -1), [query]);

  return { containerRef, ...state, ready, loading, error, asks, query, matches, goTo, scaleTo, look, step };
}
