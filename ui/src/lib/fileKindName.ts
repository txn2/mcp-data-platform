import { resolveRenderer, type RendererKind, type ResolveInput } from "@/components/renderers/registry";
import { CT } from "@/lib/contentType";
import { isSlideDeck } from "@/lib/deck";
import { sourceLanguage } from "@/lib/documentLanguage";

const NAMES: Partial<Record<RendererKind, string>> = {
  json: "JSON",
  ndjson: "Records (NDJSON)",
  image: "Picture",
  audio: "Audio",
  video: "Video",
  pdf: "PDF",
  parquet: "Data file (Parquet)",
  workbook: "Excel workbook",
  markdown: "Text page (Markdown)",
  html: "Web page",
  jsx: "Interactive page",
  svg: "Drawing (SVG)",
  graphviz: "Diagram (Graphviz)",
  d2: "Diagram (D2)",
  vegalite: "Chart",
  excalidraw: "Whiteboard (Excalidraw)",
  lottie: "Animation (Lottie)",
  dotlottie: "Animation (Lottie)",
};

const ARCHIVES: Record<string, string> = {
  "application/zip": "ZIP archive",
  "application/x-zip-compressed": "ZIP archive",
  "application/gzip": "GZIP archive",
  "application/x-tar": "TAR archive",
};

function codeName({ contentType, fileName }: ResolveInput): string {
  const { name } = sourceLanguage(contentType, fileName);
  return name.includes("/") ? "Plain text" : `Code (${name})`;
}

/** What a file is, in words: "Table (CSV)", "Picture". Never its media type. */
export function fileKindName(input: ResolveInput): string {
  const { kind, contentType } = resolveRenderer(input);
  if (kind === "table") return contentType === CT.tsv ? "Table (TSV)" : "Table (CSV)";
  if (kind === "html" && input.content && isSlideDeck(input.content)) return "Slides";
  if (kind === "code") return codeName(input);
  if (kind === "text") return "Plain text";
  return NAMES[kind] ?? ARCHIVES[contentType] ?? "File";
}
