/**
 * The renderer registry: the single place that decides how a piece of content
 * is presented.
 *
 * Every surface that shows asset or resource content (the portal viewer, the
 * public/guest viewer, collection items, the resource viewer) resolves
 * through this table, so a content type renders identically wherever it is
 * opened and a new family is added in one place rather than four.
 *
 * Each entry carries more than a component name, because the family determines
 * things the component cannot decide for itself: whether the source editor is
 * offered, whether the bytes are embedded in the page or streamed from a URL,
 * and how large a document may be before the viewer stops loading it inline.
 */

import { formatBytes } from "@/lib/format";
import { CT, resolveContentType, normalizeContentType } from "@/lib/contentType";

/** The renderer components a family can resolve to. */
export type RendererKind =
  | "json"
  | "ndjson"
  | "table"
  | "image"
  | "audio"
  | "video"
  | "pdf"
  | "parquet"
  | "workbook"
  | "markdown"
  | "html"
  | "jsx"
  | "svg"
  | "graphviz"
  | "vegalite"
  | "d2"
  | "excalidraw"
  | "lottie"
  | "dotlottie"
  | "code"
  | "text"
  | "binary";

/** CodeMirror language modes available to the code renderer and source editor. */
export type CodeLanguage =
  | "json"
  | "yaml"
  | "xml"
  | "sql"
  | "python"
  | "javascript"
  | "html"
  | "markdown";

/**
 * How the viewer obtains the content.
 *
 * `inline` means the bytes are already in hand as a string. `url` means the
 * renderer points an element at the content endpoint: the only workable option
 * for binary families, which cannot survive being embedded in a page as text,
 * and the only one that supports seeking for audio and video.
 */
export type ContentSource = "inline" | "url";

export interface RendererEntry {
  kind: RendererKind;
  /** True when the family can be opened in the source editor. */
  editable: boolean;
  source: ContentSource;
  /** CodeMirror mode for the code renderer and the source editor. */
  language?: CodeLanguage;
  /**
   * Largest document the viewer will load inline, in bytes. `null` means the
   * renderer virtualizes and has no cutoff; `url`-sourced families ignore it.
   */
  inlineLimit: number | null;
  /**
   * Largest document whose source is shown as text beside the view, in bytes,
   * where that is less than `inlineLimit`: the browser draws the document, the
   * page lays its source out as one block.
   */
  sourceLimit?: number;
  /** The delimiter for tabular families. */
  delimiter?: "," | "\t";
  /**
   * True for a `url` family whose renderer reads the content endpoint itself,
   * by byte range (Parquet, #1833) or as the server's JSON of its parts (an
   * Excel workbook's sheets, #2952), with the session's credential, so a
   * surface hands it the endpoint rather than fetching the whole object first.
   */
  readsByRange?: boolean;
}

/**
 * Default inline cutoff for families rendered as one continuous block of text.
 * Above this the viewer offers a download instead, because the browser has to
 * lay out the whole document at once.
 */
export const TEXT_INLINE_LIMIT = 2 * 1024 * 1024; // 2 MB

/**
 * Cutoff for families whose renderers virtualize. These stay responsive on
 * documents far past the text limit because only the visible rows are in the
 * DOM, so the cap exists to bound parse time and memory, not layout.
 */
export const VIRTUALIZED_INLINE_LIMIT = 32 * 1024 * 1024; // 32 MB

/**
 * Cutoff for HTML. The browser draws it in a frame of its own, so the reason
 * for the text limit does not apply, and the bound is the most the server
 * rewrites references in and prints to PDF (#3704).
 */
export const HTML_INLINE_LIMIT = 32 * 1024 * 1024; // 32 MB

/**
 * Cutoff for JSX and SVG. The browser draws both, but this page does work on
 * the whole text first: a component is compiled, a drawing is cleaned and
 * becomes part of the page. That took about a second at 8 MB in Chromium on a
 * fast laptop, and two at 16 MB, with the page not answering meanwhile (#3704).
 */
export const PREPARED_INLINE_LIMIT = 8 * 1024 * 1024; // 8 MB

/**
 * Largest file that is edited as text, whatever its family: the editor holds
 * the whole text, and a save sends all of it.
 */
export const EDIT_LIMIT = 2 * 1024 * 1024; // 2 MB

const TEXT_ENTRY: RendererEntry = {
  kind: "text",
  editable: true,
  source: "inline",
  inlineLimit: TEXT_INLINE_LIMIT,
};

const BINARY_ENTRY: RendererEntry = {
  kind: "binary",
  editable: false,
  source: "url",
  inlineLimit: null,
};

const JSON_ENTRY: RendererEntry = {
  kind: "json",
  editable: true,
  source: "inline",
  language: "json",
  inlineLimit: VIRTUALIZED_INLINE_LIMIT,
};

const XML_ENTRY: RendererEntry = {
  kind: "code",
  editable: true,
  source: "inline",
  language: "xml",
  inlineLimit: TEXT_INLINE_LIMIT,
};

const REGISTRY: Record<string, RendererEntry> = {
  [CT.json]: JSON_ENTRY,
  [CT.ndjson]: {
    kind: "ndjson",
    editable: true,
    source: "inline",
    language: "json",
    inlineLimit: VIRTUALIZED_INLINE_LIMIT,
  },
  [CT.csv]: {
    kind: "table",
    editable: true,
    source: "inline",
    inlineLimit: VIRTUALIZED_INLINE_LIMIT,
    delimiter: ",",
  },
  [CT.tsv]: {
    kind: "table",
    editable: true,
    source: "inline",
    inlineLimit: VIRTUALIZED_INLINE_LIMIT,
    delimiter: "\t",
  },
  [CT.markdown]: { kind: "markdown", editable: true, source: "inline", language: "markdown", inlineLimit: TEXT_INLINE_LIMIT },
  [CT.html]: { kind: "html", editable: true, source: "inline", language: "html", inlineLimit: HTML_INLINE_LIMIT, sourceLimit: TEXT_INLINE_LIMIT },
  [CT.jsx]: { kind: "jsx", editable: true, source: "inline", language: "javascript", inlineLimit: PREPARED_INLINE_LIMIT, sourceLimit: TEXT_INLINE_LIMIT },
  [CT.svg]: { kind: "svg", editable: true, source: "inline", language: "xml", inlineLimit: PREPARED_INLINE_LIMIT, sourceLimit: TEXT_INLINE_LIMIT },
  // Drawn sources (#2296, #2303): the drawing is the view, the source one
  // toggle away in the editor. They keep the text limit: this page lays them
  // out, plays them or has the server draw them, and none is a frame or an
  // element the browser draws from the text (#3704).
  [CT.graphviz]: { kind: "graphviz", editable: true, source: "inline", inlineLimit: TEXT_INLINE_LIMIT },
  [CT.vegalite]: { kind: "vegalite", editable: true, source: "inline", language: "json", inlineLimit: TEXT_INLINE_LIMIT },
  // Drawn by the platform (#2302): the drawing is read from the content route.
  [CT.d2]: { kind: "d2", editable: true, source: "inline", inlineLimit: TEXT_INLINE_LIMIT },
  // Drawn and edited in the portal (#2306).
  [CT.excalidraw]: { kind: "excalidraw", editable: true, source: "inline", language: "json", inlineLimit: TEXT_INLINE_LIMIT },
  // Played (#2308): JSON in hand, or an uploaded archive read from its URL.
  [CT.lottie]: { kind: "lottie", editable: true, source: "inline", language: "json", inlineLimit: TEXT_INLINE_LIMIT },
  [CT.dotlottie]: { kind: "dotlottie", editable: false, source: "url", inlineLimit: null },
  [CT.xml]: XML_ENTRY,
  [CT.yaml]: { kind: "code", editable: true, source: "inline", language: "yaml", inlineLimit: TEXT_INLINE_LIMIT },
  [CT.sql]: { kind: "code", editable: true, source: "inline", language: "sql", inlineLimit: TEXT_INLINE_LIMIT },
  [CT.python]: { kind: "code", editable: true, source: "inline", language: "python", inlineLimit: TEXT_INLINE_LIMIT },
  [CT.javascript]: { kind: "code", editable: true, source: "inline", language: "javascript", inlineLimit: TEXT_INLINE_LIMIT },
  "text/css": { kind: "code", editable: true, source: "inline", inlineLimit: TEXT_INLINE_LIMIT },
  [CT.plain]: TEXT_ENTRY,
  [CT.pdf]: { kind: "pdf", editable: false, source: "url", inlineLimit: null },
  // Read from the content endpoint by byte range (#1833): the footer first,
  // then one row group at a time, so a large file costs what is on screen.
  [CT.parquet]: { kind: "parquet", editable: false, source: "url", inlineLimit: null, readsByRange: true },
  // Read as JSON from the content route's ?sheets=1 answer, one sheet and one
  // page of rows at a time (#2952): the server reads the workbook, the browser
  // never fetches it whole.
  [CT.xlsx]: { kind: "workbook", editable: false, source: "url", inlineLimit: null, readsByRange: true },
  [CT.xlsm]: { kind: "workbook", editable: false, source: "url", inlineLimit: null, readsByRange: true },
};

/**
 * Every content type the registry names outright.
 *
 * Exported so the question "does everything the viewer renders get a tile?" can
 * be asked of this table rather than answered by a second one kept by hand,
 * which is what let seven families the viewer lays out every day keep a
 * content-type icon forever (#1754). The prefix families below are not in it:
 * they are a rule, not a list, and the capturer narrows image/ to the types a
 * browser can actually decode.
 */
export const REGISTERED_CONTENT_TYPES: string[] = Object.keys(REGISTRY);

/** Media families resolved by their type prefix rather than an exact match. */
const PREFIX_KINDS: Array<{ prefix: string; entry: RendererEntry }> = [
  { prefix: "image/", entry: { kind: "image", editable: false, source: "url", inlineLimit: null } },
  { prefix: "audio/", entry: { kind: "audio", editable: false, source: "url", inlineLimit: null } },
  { prefix: "video/", entry: { kind: "video", editable: false, source: "url", inlineLimit: null } },
];

export interface ResolveInput {
  contentType: string;
  fileName?: string;
  /**
   * The content itself, when the caller already holds it. Supplying it lets the
   * registry fall back to content detection for assets stored under a generic
   * type before the server settled types at write time.
   */
  content?: string;
}

export interface Resolution extends RendererEntry {
  /** The canonical type the content resolved to. */
  contentType: string;
}

/**
 * Resolves the renderer for a piece of content. The declared type wins when it
 * is specific; otherwise the filename and then the content itself are consulted,
 * under the same passive-only rule the server applies.
 */
export function resolveRenderer(input: ResolveInput): Resolution {
  const contentType = resolveContentType(input.contentType, input.fileName, input.content);

  const exact = REGISTRY[contentType];
  if (exact) return { ...exact, contentType };

  for (const { prefix, entry } of PREFIX_KINDS) {
    if (contentType.startsWith(prefix)) return { ...entry, contentType };
  }

  // A structured suffix names the syntax even when the full type is
  // unregistered, as with application/vnd.acme.report+json.
  if (contentType.endsWith("+json")) return { ...JSON_ENTRY, contentType };
  if (contentType.endsWith("+xml")) return { ...XML_ENTRY, contentType };
  if (contentType.startsWith("text/")) return { ...TEXT_ENTRY, contentType };

  return { ...BINARY_ENTRY, contentType };
}

/**
 * The CodeMirror language for a content type, for the source editor. Returns
 * undefined when the type has no mode, in which case the editor runs plain.
 */
export function languageForContentType(contentType: string, fileName?: string): CodeLanguage | undefined {
  return resolveRenderer({ contentType, fileName }).language;
}

/**
 * True when content of this type can be opened in the source editor. Replaces
 * the old `isTextContent` substring test: editability is a property of the
 * family, not of whether its type string happens to contain "text".
 */
export function isEditableContent(contentType: string, fileName?: string): boolean {
  return resolveRenderer({ contentType, fileName }).editable;
}

/** True when the family's renderer reads the content endpoint itself, by range. */
export function readsByRange(contentType: string, fileName?: string): boolean {
  return resolveRenderer({ contentType, fileName }).readsByRange === true;
}

/** True when the family renders from a content URL rather than embedded bytes. */
export function rendersFromURL(contentType: string, fileName?: string): boolean {
  return resolveRenderer({ contentType, fileName }).source === "url";
}

/**
 * True when a document of this size exceeds its family's inline cutoff and the
 * viewer should offer a download instead of loading it.
 */
export function exceedsInlineLimit(contentType: string, sizeBytes: number, fileName?: string): boolean {
  const entry = resolveRenderer({ contentType, fileName });
  if (entry.source === "url" || entry.inlineLimit === null) return false;
  return sizeBytes > entry.inlineLimit;
}

/** True when the source of a document this large is not shown as text. */
export function exceedsSourceLimit(contentType: string, sizeBytes: number, fileName?: string): boolean {
  const { sourceLimit } = resolveRenderer({ contentType, fileName });
  return (sourceLimit !== undefined && sizeBytes > sourceLimit) || exceedsInlineLimit(contentType, sizeBytes, fileName);
}

/** True when a file this large is not edited as text. */
export const exceedsEditLimit = (sizeBytes: number): boolean => sizeBytes > EDIT_LIMIT;

/** Why a file this large is not edited here, or undefined when it can be. */
export const whyNotEdited = (sizeBytes: number): string | undefined =>
  exceedsEditLimit(sizeBytes) ? `This file is ${formatBytes(sizeBytes)}. Files up to ${formatBytes(EDIT_LIMIT)} can be edited here.` : undefined;

/**
 * How a surface reads a stored file before rendering it, decided by the family's
 * own limits and nothing else (#1874):
 *
 * - `fetch`: read the content as text and hand it to the renderer. Every inline
 *   family under its `inlineLimit`, and a file under a generic type small
 *   enough to read, since the text is what detection resolves its family from.
 * - `too-large`: an inline family past its `inlineLimit`. The surface offers
 *   the download instead and never requests the content.
 * - `url`: the renderer loads the content endpoint itself.
 *
 * There is no fourth answer, which is the point: a surface that asks this
 * cannot leave a file neither fetched nor refused, the state that span forever.
 */
export type ContentLoad = "fetch" | "too-large" | "url";

export function contentLoad(contentType: string, sizeBytes: number, fileName?: string): ContentLoad {
  const entry = resolveRenderer({ contentType, fileName });
  if (entry.kind === "binary") return sizeBytes > TEXT_INLINE_LIMIT ? "url" : "fetch";
  if (entry.source === "url") return "url";
  return exceedsInlineLimit(contentType, sizeBytes, fileName) ? "too-large" : "fetch";
}

/** A short, human-readable name for a content type, for metadata displays. */
export function familyLabel(contentType: string): string {
  const n = normalizeContentType(contentType);
  const labels: Record<string, string> = {
    [CT.json]: "JSON",
    [CT.ndjson]: "JSON Lines",
    [CT.csv]: "CSV",
    [CT.tsv]: "TSV",
    [CT.xml]: "XML",
    [CT.yaml]: "YAML",
    [CT.markdown]: "Markdown",
    [CT.html]: "HTML",
    [CT.jsx]: "React component",
    [CT.svg]: "SVG",
    [CT.graphviz]: "Graphviz graph",
    [CT.vegalite]: "Vega-Lite chart",
    [CT.d2]: "D2 diagram",
    [CT.excalidraw]: "Excalidraw scene",
    [CT.lottie]: "Lottie animation",
    [CT.dotlottie]: "dotLottie animation",
    [CT.pdf]: "PDF",
    [CT.parquet]: "Parquet",
    [CT.xlsx]: "Excel workbook",
    [CT.xlsm]: "Excel workbook with macros",
    [CT.plain]: "Plain text",
    [CT.octet]: "Binary",
  };
  if (labels[n]) return labels[n];
  if (n.startsWith("image/")) return `Image (${n.slice(6).toUpperCase()})`;
  if (n.startsWith("audio/")) return `Audio (${n.slice(6).toUpperCase()})`;
  if (n.startsWith("video/")) return `Video (${n.slice(6).toUpperCase()})`;
  return n || "Unknown";
}
