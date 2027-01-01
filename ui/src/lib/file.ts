// How a file is named and what it is called, wherever files are listed (#3284).

export type FilePictureKind = "picture" | "table" | "code" | "text" | "archive" | "key" | "video" | "sound" | "file";

const PICTURES = ["jpg", "jpeg", "png", "webp", "gif", "svg", "heic", "heif", "avif", "bmp"];

const KINDS: Record<string, [FilePictureKind, string]> = {
  pdf: ["text", "PDF"], md: ["text", "Text"], txt: ["text", "Text"], docx: ["text", "Document"],
  csv: ["table", "Table"], tsv: ["table", "Table"], xlsx: ["table", "Workbook"], parquet: ["table", "Table"],
  html: ["code", "Page"], css: ["code", "Style"], js: ["code", "Script"], mjs: ["code", "Script"], py: ["code", "Script"], sql: ["code", "Query"],
  json: ["code", "Data"], yaml: ["code", "Data"], yml: ["code", "Data"], xml: ["code", "Data"],
  zip: ["archive", "Archive"], gz: ["archive", "Archive"], tar: ["archive", "Archive"],
  pem: ["key", "Certificate"], crt: ["key", "Certificate"], cer: ["key", "Certificate"],
  mp4: ["video", "Video"], webm: ["video", "Video"], mov: ["video", "Video"],
  mp3: ["sound", "Audio"], wav: ["sound", "Audio"], ogg: ["sound", "Audio"],
};

/** The ending of a name, in small letters: "jpg". */
export const endingOf = (name: string): string => /\.([a-z0-9]{1,8})$/i.exec(name)?.[1]?.toLowerCase() ?? "";

export const isPicture = (name: string): boolean => PICTURES.includes(endingOf(name));

/** The types a browser can draw. A photo in Apple's format is a picture it cannot. */
const DRAWN = /^image\/(jpe?g|png|webp|gif|svg\+xml|avif|bmp)\b/i;
/** A type that says nothing about what the file is. */
const UNSAID = /^(application|binary)\/octet-stream\b/i;

/** What a browser can draw, by its type, and by the ending of its name where no type says it. */
export const canDraw = (name: string, type = ""): boolean => (type && !UNSAID.test(type) ? DRAWN.test(type) : isPicture(name) && !/^hei[cf]$/.test(endingOf(name)));

/** What a file is, in a word a person uses. */
export function fileKind(name: string): { picture: FilePictureKind; word: string } {
  if (isPicture(name)) return { picture: "picture", word: "Image" };
  const [picture, word] = KINDS[endingOf(name)] ?? ["file", "File"];
  return { picture, word };
}

const SHORT = 20;
const KEPT = 5;

/** A name in two parts, so that one too long for its line is cut in the middle and keeps its ending. */
export function nameParts(name: string): [start: string, end: string] {
  const ending = endingOf(name);
  if (!ending || name.length <= SHORT) return [name, ""];
  const at = name.length - ending.length - KEPT;
  return [name.slice(0, at), name.slice(at)];
}

/** "report.csv" with 2 is "report (2).csv", in the folder it had. */
export function numbered(name: string, n: number, sign: (n: number) => string = (x) => ` (${x})`): string {
  const ending = endingOf(name);
  const base = ending ? name.slice(0, -ending.length - 1) : name;
  return `${base}${sign(n)}${ending ? `.${ending}` : ""}`;
}
