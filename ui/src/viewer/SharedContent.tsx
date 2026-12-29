import { lazy, Suspense, useEffect, useMemo, useState, type ReactNode } from "react";

import { ErrorBoundary } from "@/components/ErrorBoundary";
import { ContentRenderer } from "@/components/renderers/ContentRenderer";
import { exceedsInlineLimit, resolveRenderer } from "@/components/renderers/registry";
import { Button } from "@/components/ui/button";
import { TooLargeToShow, ViewerIn, ViewerOpening, ViewerSays } from "@/components/ui/viewer";
import { AssetLinkContext, contentAssetLinks, portalAssetHref } from "@/lib/assetLinks";
import type { SharedFile } from "./shared";

// Behind the same boundary the other families use, so that the entry chunk
// carries React and the registry and nothing of one kind of file.
const MarkdownRenderer = lazy(() => import("@/components/renderers/MarkdownRenderer").then((m) => ({ default: m.MarkdownRenderer })));
const PlainText = lazy(() => import("@/components/renderers/PlainText").then((m) => ({ default: m.PlainText })));

const Failed = ({ onRetry }: { onRetry: () => void }) => (
  <ViewerSays error title="The content could not be loaded" actions={<Button type="button" onClick={onRetry}>Try again</Button>}>
    Check your connection and try again.
  </ViewerSays>
);

/** Around everything that arrives on demand: a part that does not come must not take the page with it. */
export const Arriving = ({ children }: { children: ReactNode }) => (
  <ErrorBoundary fallback={<Failed onRetry={() => window.location.reload()} />}>
    <Suspense fallback={<ViewerOpening />}>{children}</Suspense>
  </ErrorBoundary>
);

export const Words = ({ text }: { text: string }) => <Arriving><MarkdownRenderer content={text} bare /></Arriving>;

/** The kinds that are drawn from a text a person can read. */
const WRITTEN = new Set(["markdown", "graphviz", "vegalite", "d2", "excalidraw", "lottie"]);

/** What the text behind the page is a picture or a page of, or null when there is no such text. */
export function writtenAs(file: SharedFile, name: string): "page" | "picture" | null {
  const { kind } = resolveRenderer({ contentType: file.contentType, fileName: name, content: file.content });
  if (!WRITTEN.has(kind)) return null;
  return kind === "markdown" ? "page" : "picture";
}

type Text = { text?: string; failed?: boolean };

/** The file's text: from the page, or read now when it was too long to be in it. */
function useText(file: SharedFile, wanted: boolean): Text & { retry: () => void } {
  const [got, setGot] = useState<Text>({});
  const [attempt, setAttempt] = useState(0);
  const needed = wanted && !!file.text;
  useEffect(() => {
    if (!needed) return;
    const stop = new AbortController();
    setGot({});
    fetch(file.url, { signal: stop.signal, credentials: "include" })
      .then(async (res) => setGot(res.ok ? { text: await res.text() } : { failed: true }))
      .catch(() => { if (!stop.signal.aborted) setGot({ failed: true }); });
    return () => stop.abort();
  }, [needed, file.url, attempt]);
  return { ...(needed ? got : { text: file.content }), retry: () => setAttempt((n) => n + 1) };
}

/**
 * The file, in the viewer of its kind. A link in it to another asset leads to
 * that asset's page in the portal, which asks to sign in: sharing one asset
 * makes no other one public (#2432).
 */
export function SharedContent({ file, name, source, controlsSlot, noDownload }: {
  file: SharedFile;
  name: string;
  /** Show the text behind it. */
  source?: boolean;
  controlsSlot?: HTMLElement | null;
  /** The page has the download itself, or the link has ended. */
  noDownload?: boolean;
}) {
  const large = !!file.text && exceedsInlineLimit(file.contentType, file.sizeBytes, name);
  const { text, failed, retry } = useText(file, !large);
  const follower = useMemo(() => ({ links: contentAssetLinks(text ?? ""), open: (id: string) => window.location.assign(portalAssetHref(id)) }), [text]);
  if (large) {
    return <TooLargeToShow size={file.sizeBytes} limit={resolveRenderer({ contentType: file.contentType, fileName: name }).inlineLimit ?? 0} />;
  }
  if (failed) return <Failed onRetry={retry} />;
  if (file.text && text === undefined) return <ViewerOpening />;
  const { kind } = resolveRenderer({ contentType: file.contentType, fileName: name, content: text });
  return (
    <AssetLinkContext.Provider value={follower}>
      <ViewerIn fill download={noDownload ? "place" : "viewer"} file={{ url: file.url, name }}>
        <Arriving>{view(kind)}</Arriving>
      </ViewerIn>
    </AssetLinkContext.Provider>
  );

  function view(as: string) {
    if (source) return <PlainText text={text ?? ""} fileName={name} />;
    if (as === "markdown") return <MarkdownRenderer content={text ?? ""} fileName={name} />;
    return <ContentRenderer contentType={file.contentType} content={text} fileName={name} contentUrl={file.url} sizeBytes={file.sizeBytes} controlsSlot={controlsSlot} />;
  }
}
