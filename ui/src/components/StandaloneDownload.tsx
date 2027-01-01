import { useCallback, useState, type ReactNode } from "react";
import { Download } from "lucide-react";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { resolveRenderer } from "@/components/renderers/registry";
import { DownloadControl } from "@/components/download/DownloadControl";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { failedWith, saveDownload, useDownload, type DownloadEnd, type MissingPart } from "@/components/download/useDownload";
import { withSession } from "@/lib/desktopApp";
import { fetchWithProgress, saveBlob, type DownloadProgress } from "@/lib/download";

/**
 * Download of an HTML or JSX asset as one self-contained file (#2530).
 *
 * The stored source of a deck or a JSX dashboard does not run on its own: it
 * names the platform's served runtimes, its declared images and fonts, and for
 * JSX the libraries the viewer resolves. Each content route a portal or share
 * page downloads from has a .../standalone beside it that answers one HTML file
 * with all of that inside it. An asset that reads the platform's data while it
 * renders (a declared data file, an embedded form, the basemap archive) is
 * answered 409, and the reader is offered the source as stored instead
 * (?source=stored on the content route). Every other content type downloads as
 * it always has.
 */

/** The header the platform names those files in, as URL-escaped JSON. */
export const NOTICES_HEADER = "X-Standalone-Notices";

/**
 * The content routes a standalone route sits beside: an asset on the portal,
 * and a share's asset or collection item. The admin console's content route
 * has none.
 */
const CONTENT_ROUTE = /^(?:\/api\/v1\/portal\/assets\/[^/?#]+|\/portal\/view\/[^/?#]+(?:\/items\/[^/?#]+)?)\/content$/;

/** Headers a page adds to its own reads: the portal's API-key sign-in. */
export type AuthHeaders = () => Record<string, string>;
const noHeaders: AuthHeaders = () => ({});

/** Whether an asset of this type downloads as a standalone file. */
export function isStandaloneType(contentType: string, fileName?: string): boolean {
  const kind = resolveRenderer({ contentType, fileName }).kind;
  return kind === "html" || kind === "jsx";
}

/**
 * The standalone route beside a content route, or null for a URL that is not
 * one (a version's content, a signed URL), which downloads as stored.
 */
export function standaloneUrlFor(contentUrl: string): string | null {
  const bare = contentUrl.split(/[?#]/)[0] ?? "";
  if (!CONTENT_ROUTE.test(bare)) return null;
  return bare.replace(/\/content$/, "/standalone");
}

/** The content route asked for the asset as stored, with no rewrite. */
export function storedSourceUrlFor(contentUrl: string): string {
  const bare = contentUrl.split("#")[0] ?? contentUrl;
  return bare + (bare.includes("?") ? "&" : "?") + "source=stored";
}

/** Why there is no offline copy, asked about in a dialog that offers the original instead. */
export interface Unmade {
  because: "platform-data" | "too-large" | "build";
  reasons: string[];
}

/** What a standalone download came to: saved, why it was not, or what the reader is asked instead. */
export type StandaloneOutcome = { missing: MissingPart[] } | { unmade: Unmade } | DownloadEnd;

export function readNotices(header: string | null): MissingPart[] {
  if (!header) return [];
  try {
    const parsed: unknown = JSON.parse(decodeURIComponent(header.replace(/\+/g, " ")));
    if (!Array.isArray(parsed)) return [];
    return parsed.filter(
      (n): n is MissingPart =>
        typeof n === "object" && n !== null && typeof (n as MissingPart).url === "string",
    );
  } catch {
    return [];
  }
}

/** The file name a standalone download is saved under. */
export function standaloneFileName(name: string): string {
  const dot = name.lastIndexOf(".");
  return (dot > 0 ? name.slice(0, dot) : name) + ".html";
}

async function readReasons(res: Response): Promise<string[]> {
  try {
    const body = (await res.json()) as { reasons?: unknown };
    return Array.isArray(body.reasons) ? body.reasons.filter((r): r is string => typeof r === "string") : [];
  } catch {
    return [];
  }
}

const UNMADE: Record<number, Unmade["because"]> = { 409: "platform-data", 413: "too-large", 422: "build" };

/**
 * Builds the standalone file and saves it, or says why it did not: preparing
 * until the platform answers, then the bytes read (#2614).
 */
export async function downloadStandalone(
  standaloneUrl: string,
  name: string,
  headers: AuthHeaders = noHeaders,
  report: (p: DownloadProgress) => void = () => {},
  signal?: AbortSignal,
): Promise<StandaloneOutcome> {
  const got = await fetchWithProgress(() => withSession(() => fetch(standaloneUrl, { credentials: "include", headers: headers(), signal })), report, true);
  if (got.ok) {
    signal?.throwIfAborted();
    saveBlob(got.blob, standaloneFileName(name));
    return { missing: readNotices(got.res.headers.get(NOTICES_HEADER)) };
  }
  const because = got.status === null ? undefined : UNMADE[got.status];
  if (because) return { unmade: { because, reasons: got.res ? await readReasons(got.res) : [] } };
  return failedWith(got);
}

/** A read of a URL with the page's own headers. */
function opener(url: string, headers: AuthHeaders): (signal?: AbortSignal) => Promise<Response> {
  return (signal) => withSession(() => fetch(url, { credentials: "include", headers: headers(), signal }));
}

/**
 * The download for one page: `start` downloads an asset, `original` downloads
 * it exactly as it was saved, `progress` is how far it has got for the control
 * that started it, and `dialog` is what the page renders to show what came of
 * it: the card of the download, or a question (#2614).
 */
export function useStandaloneDownload(headers: AuthHeaders = noHeaders): {
  start: (contentUrl: string, name: string, contentType: string) => Promise<void>;
  original: (contentUrl: string, name: string) => Promise<void>;
  busy: boolean;
  progress: DownloadProgress | null;
  dialog: ReactNode;
} {
  const [last, setLast] = useState<{ contentUrl: string; name: string } | null>(null);
  const [unmade, setUnmade] = useState<Unmade | null>(null);
  const download = useDownload();
  const run = download.run;

  const original = useCallback(
    (contentUrl: string, name: string) => run(name, saveDownload(opener(storedSourceUrlFor(contentUrl), headers), name), name, "original"),
    [headers, run],
  );
  const start = useCallback(
    (contentUrl: string, name: string, contentType: string) => {
      const standaloneUrl = isStandaloneType(contentType, name) ? standaloneUrlFor(contentUrl) : null;
      // Any other type, or a content URL with no standalone route beside
      // it, downloads what the content route serves, as it always has.
      if (!standaloneUrl) return run(name, saveDownload(opener(contentUrl, headers), name));
      setLast({ contentUrl, name });
      return run(standaloneFileName(name), async (report, signal) => {
        const end = await downloadStandalone(standaloneUrl, name, headers, report, signal);
        if (!("unmade" in end)) return end;
        signal?.throwIfAborted();
        setUnmade(end.unmade);
        return { asked: true };
      }, undefined, "offline");
    },
    [headers, run],
  );

  const getOriginal = () => {
    setUnmade(null);
    if (last) void original(last.contentUrl, last.name);
  };
  const dialog = unmade
    ? <UnmadeDialog unmade={unmade} onClose={() => setUnmade(null)} onOriginal={getOriginal} />
    : <DownloadStatus download={download} onOriginal={getOriginal} />;
  return { start, original, busy: download.busy, progress: download.progress, dialog };
}

const WORDS: Record<Unmade["because"], { title: string; text: ReactNode; why: string }> = {
  "platform-data": {
    title: "An offline copy would not include data",
    text: <><p>This page loads its data from the platform. In an offline copy, its charts and tables would be empty.</p><p>To send the data to someone, share the page. To edit the page, download the original file.</p></>,
    why: "Content that requires the platform",
  },
  "too-large": {
    title: "File too large",
    text: "With images included, the file would exceed the limit of 32 MB. The original file is smaller, but needs an internet connection to show images.",
    why: "Details",
  },
  build: {
    title: "The offline copy could not be created",
    text: "Some content could not be included. The original file works, but needs an internet connection to show everything.",
    why: "Content that could not be included",
  },
};

// A form and a map are not numbers: a page that needs the platform only for
// those would not have empty tables.
const FORM_OR_MAP = /embeds a form|map tiles/;
const PARTS_ONLY = {
  title: "An offline copy would not work",
  text: <><p>Parts of this page, such as forms or maps, work only on the platform.</p><p>To send it to someone, share the page. To edit the page, download the original file.</p></>,
};

/** There is no offline copy: why, and the original file instead. */
export function UnmadeDialog({ unmade, onClose, onOriginal }: { unmade: Unmade; onClose: () => void; onOriginal: () => void }) {
  const { because, reasons } = unmade;
  const partsOnly = because === "platform-data" && reasons.length > 0 && reasons.every((r) => FORM_OR_MAP.test(r));
  const words = { ...WORDS[because], ...(partsOnly ? PARTS_ONLY : {}) };
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={words.title}
      description={words.text}
      affected={reasons.length > 0 ? { label: words.why, items: reasons } : undefined}
      confirmLabel="Download original file"
      onConfirm={onOriginal}
    />
  );
}

/**
 * A Download control: the standalone download for an HTML or JSX asset on a
 * content route that has one, and a plain link to the content for anything
 * else, as it has always been.
 */
export function DownloadButton({
  contentUrl,
  name,
  contentType,
  size,
  variant = "default",
  icon,
  authHeaders = noHeaders,
}: {
  contentUrl: string;
  name: string;
  contentType: string;
  size?: "sm" | "default";
  variant?: "default" | "outline";
  /** Only the sign, where a phone has no room for the word. */
  icon?: boolean;
  /** The page's own read headers; the portal passes its API-key sign-in. */
  authHeaders?: AuthHeaders;
}) {
  const { start, original, progress, dialog } = useStandaloneDownload(authHeaders);
  if (!isStandaloneType(contentType, name) || !standaloneUrlFor(contentUrl)) {
    return (
      <Button asChild size={icon ? "icon" : size} variant={variant}>
        <a href={contentUrl} download={name} aria-label={icon ? "Download" : undefined}>
          <Download aria-hidden />
          {!icon && "Download"}
        </a>
      </Button>
    );
  }
  return (
    <>
      <DownloadControl progress={progress} variant={variant} size={size} icon={icon} onClick={() => void start(contentUrl, name, contentType)} onOriginal={() => void original(contentUrl, name)} />
      {dialog}
    </>
  );
}
