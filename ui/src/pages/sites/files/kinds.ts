import { ArrowRight, Braces, File, FileCode, FileText, Film, Image, Palette, Table2, Type, type LucideIcon } from "lucide-react";

import { endingOf } from "@/lib/file";

// What a file of a website is, in the words of somebody who is not a web
// developer (#3388).

const KINDS: Record<string, [string, LucideIcon]> = {
  html: ["Page", FileText], htm: ["Page", FileText], md: ["Page content", FileText], css: ["Stylesheet", Palette], js: ["Script", FileCode], mjs: ["Script", FileCode], tsx: ["Script source", FileCode], ts: ["Script source", FileCode], jsx: ["Script source", FileCode],
  json: ["Data", Braces], xml: ["Data", Braces], yaml: ["Data", Braces], yml: ["Data", Braces], csv: ["Data", Table2], txt: ["Text", FileText], pdf: ["PDF", FileText],
  png: ["Image", Image], jpg: ["Image", Image], jpeg: ["Image", Image], webp: ["Image", Image], gif: ["Image", Image], avif: ["Image", Image], ico: ["Image", Image], svg: ["Image", Image],
  woff: ["Font", Type], woff2: ["Font", Type], ttf: ["Font", Type], otf: ["Font", Type], mp4: ["Video", Film], webm: ["Video", Film],
};

export function kindOf(path: string): { word: string; icon: LucideIcon } {
  if (path === "_redirects") return { word: "Redirects", icon: ArrowRight };
  if (path.startsWith("_layouts/")) return { word: "Page template", icon: FileCode };
  if (path.startsWith("_includes/")) return { word: "Partial", icon: FileCode };
  const [word, icon] = KINDS[endingOf(path)] ?? ["File", File];
  return { word, icon };
}

export const isPageFile = (path: string) => /\.html?$/i.test(path) && !path.startsWith("_");
export const isTemplate = (path: string) => /^_(layouts|includes)\//.test(path);
export const isPictureFile = (path: string) => kindOf(path).word === "Image";
/** It can be opened and changed as text. A drawing is a picture and a text. */
export const isTextFile = (path: string, type = "") => (path === "_redirects" || path === "_headers" || endingOf(path) === "svg" || /^text\/|json|xml|javascript/.test(type) || !["Image", "Font", "Video", "PDF", "File"].includes(kindOf(path).word)) && !/^(image\/(?!svg)|font\/|video\/)/.test(type);

/** What a file does, where its name does not say it. */
const DOES: Record<string, string> = { "index.html": "Home page", "404.html": "Shown when an address is not found", _redirects: "List of redirects", _headers: "HTTP headers sent with each page" };
export const doesWhat = (path: string) => DOES[path] ?? "";
export const FOLDER_DOES: Record<string, string> = { "_layouts/": "Page templates", "_includes/": "Shared page components" };

export const baseOf = (path: string) => path.split("/").filter(Boolean).pop() ?? path;
export const folderOf = (path: string) => path.slice(0, path.replace(/\/$/, "").lastIndexOf("/") + 1);

/** Where visitors find a file: "/news/holidays" for "news/holidays.html". */
export const addressPath = (path: string) => `/${path.replace(/(^|\/)index\.html?$/, "$1").replace(/\.html?$/, "")}`;
/** The files with an underscore make pages, and nobody opens them. */
export const hasAddress = (path: string) => !path.startsWith("_");

const LONGEST = 1024;
/** Why a file cannot have this name, or "". */
export function nameProblem(path: string): string {
  if (/\\|\/\/|(^|\/)\.\.?(\/|$)|(^|\/)\.(?!well-known(\/|$))/.test(path)) return "A name cannot start with a dot, and it cannot contain \\ or //.";
  return [...path].length > LONGEST ? "The path can have up to 1,024 characters." : "";
}

/** "news/" for "/News " and "" for the top. A folder that does not exist yet is made with its first file. */
export const cleanFolder = (text: string) => {
  const t = text.trim().replace(/^\/+|\/+$/g, "").replace(/\s+/g, "-");
  return t && `${t}/`;
};
