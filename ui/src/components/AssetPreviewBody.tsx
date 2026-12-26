import { useEffect, useState, type ReactNode } from "react";

import { authedFetch } from "@/api/authed";
import { apiFetchRaw, BASE_URL } from "@/api/portal/client";
import { ContentRenderer } from "@/components/renderers/ContentRenderer";
import { contentLoad, readsByRange, resolveRenderer } from "@/components/renderers/registry";
import { FileNotLoaded, TooLargeToShow, ViewerOpening } from "@/components/ui/viewer";
import { ContentFetchError, contentErrorLabel, fetchContentText } from "@/lib/contentFetch";
import { useContentUrl } from "@/lib/useContentUrl";

interface Props {
  assetId: string;
  assetName: string;
  contentType: string;
  sizeBytes?: number;
  /** Where its content is read, where that is not the asset itself: "/trash/asset/a1/content". */
  path?: string;
  /** In place of the viewer's own words when the asset is not there any more. */
  whenGone?: ReactNode;
  /** Its whole address, where the portal's own routes do not have it: "/api/v1/admin/assets/a1/content". */
  url?: string;
  /** Text that was changed here and is not saved yet. */
  draft?: string;
  /** Turns on changing a drawing where it is shown. */
  onEdit?: (text: string) => void;
  /** Where the buttons of a page or presentation go. */
  slot?: HTMLElement | null;
}

export const contentUrlOf = (assetId: string) => `${BASE_URL}/assets/${assetId}/content`;

/**
 * The text read a preview makes for a family that renders from text: nothing
 * unless `enabled`, and again on retry.
 */
function usePreviewText(path: string, whole: string | undefined, enabled: boolean) {
  const [content, setContent] = useState<string | null>(null);
  const [error, setError] = useState<unknown>(null);
  // Bumped by retry, so the read runs again after a failure.
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    if (!enabled) return;
    let cancelled = false;
    setContent(null);
    setError(null);
    fetchContentText(() => (whole ? authedFetch(whole) : apiFetchRaw(path)))
      .then((text) => {
        if (!cancelled) setContent(text);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err);
      });
    return () => { cancelled = true; };
  }, [path, whole, enabled, attempt]);

  return { content, error, retry: () => setAttempt((n) => n + 1) };
}

function NotLoaded({ error, retry, whenGone }: { error: unknown; retry: () => void; whenGone?: ReactNode }) {
  const gone = error instanceof ContentFetchError && error.status === 404;
  if (gone && whenGone) return whenGone;
  return <FileNotLoaded gone={gone} details={contentErrorLabel(error)} onRetry={retry} />;
}

const limitOf = (contentType: string, fileName: string) => resolveRenderer({ contentType, fileName }).inlineLimit ?? 0;

/** The document's text or its address, whichever this kind of file is drawn from, and how reading that one goes. */
function useDocument({ contentType, sizeBytes, assetName, path, url }: { contentType: string; sizeBytes: number; assetName: string; path: string; url?: string }) {
  const contentUrl = url ?? BASE_URL + path;
  const load = contentLoad(contentType, sizeBytes, assetName);
  const text = usePreviewText(path, url, load === "fetch");
  const media = useContentUrl(contentUrl, load === "url" && !readsByRange(contentType, assetName));
  const read = load === "url" ? { error: media.error, retry: media.retry, waiting: media.loading } : { error: text.error, retry: text.retry, waiting: text.content === null };
  return { ...read, tooLarge: load === "too-large", content: text.content ?? undefined, address: media.src || contentUrl };
}

/** The document of an asset, as every quick look at it shows it. */
export function PreviewBody({ assetId, assetName, contentType, sizeBytes = 0, path = `/assets/${assetId}/content`, url, whenGone, draft, onEdit, slot }: Props) {
  const { tooLarge, content, address, ...read } = useDocument({ contentType, sizeBytes, assetName, path, url });

  if (tooLarge) return <TooLargeToShow size={sizeBytes} limit={limitOf(contentType, assetName)} />;
  if (read.error) return <NotLoaded error={read.error} retry={read.retry} whenGone={whenGone} />;
  if (read.waiting) return <ViewerOpening />;
  return (
    <ContentRenderer
      contentType={contentType}
      content={draft ?? content}
      fileName={assetName}
      // What is not saved yet has no address to download or print it from.
      contentUrl={draft === undefined ? address : undefined}
      sizeBytes={sizeBytes}
      onEdit={onEdit}
      controlsSlot={slot}
    />
  );
}
