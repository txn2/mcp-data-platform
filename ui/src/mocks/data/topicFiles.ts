import type { EventFile } from "@/api/portal/types";
import { MOCKUPS } from "../isMockups";
import { allFiles } from "./fileStore";
import { bookingPages } from "./mockupFiles";
import { mockResources } from "./resources";

// The files of the made-up topics (#3597): drawn photos, and the terms of the
// photographer. Like the booking pages they are there only where the mockups
// are drawn, and a topic says the same without them elsewhere.

const scene = (parts: string) => `<svg xmlns="http://www.w3.org/2000/svg" width="480" height="320" viewBox="0 0 480 320">${parts}</svg>`;
const box = (x: number, y: number, w: number, h: number, fill: string) => `<rect x="${x}" y="${y}" width="${w}" height="${h}" fill="${fill}"/>`;
const row = (n: number, x: number, step: number, y: number, w: number, h: number, fill: string) => Array.from({ length: n }, (_, i) => box(x + i * step, y, w, h, fill)).join("");
const person = (x: number, fill: string) => `<circle cx="${x}" cy="176" r="13" fill="#e8c9a8"/><path d="M${x - 20} 250v-34a20 20 0 0 1 40 0v34z" fill="${fill}"/>`;

const FRONT = scene(box(0, 0, 480, 320, "#bcd7ea") + box(70, 60, 340, 200, "#c9825b") + row(4, 100, 78, 90, 46, 52, "#f5ecd8") + row(2, 100, 234, 176, 46, 60, "#f5ecd8") + box(200, 170, 80, 90, "#3f5a66") + box(0, 260, 480, 60, "#9aa3a8"));
const ROOM = scene(box(0, 0, 480, 220, "#efe6d6") + box(0, 220, 480, 100, "#b98d62") + row(3, 50, 135, 40, 105, 120, "#cfe5ef") + row(4, 40, 105, 250, 80, 24, "#4d7f7a"));
const PIER = scene(box(0, 0, 480, 190, "#f2b38b") + `<circle cx="350" cy="150" r="42" fill="#fbe3b0"/>` + box(0, 190, 480, 130, "#4a6f86") + box(40, 170, 250, 14, "#5b4334") + row(5, 56, 52, 184, 9, 86, "#5b4334") + box(90, 110, 120, 60, "#7c4f3a"));
const GROUP = scene(box(0, 0, 480, 210, "#cfe1ea") + box(0, 210, 480, 110, "#b79a78") + ["#4d7f7a", "#c9825b", "#5b6f9a", "#a8577e", "#7a8f4d"].map((c, i) => person(100 + i * 70, c)).join(""));

const PICTURES = { "Harbor Street, front.jpg": FRONT, "Old Mill, studio.jpg": ROOM, "The Pier, evening.jpg": PIER, "First page, group.jpg": GROUP };

/** Puts a file where the discussions of the website keep theirs. */
function keep(name: string, mime_type: string, content: string, size_bytes: number): EventFile {
  const id = `file-topic-${name.replace(/\W+/g, "-").toLowerCase()}`;
  allFiles.push({ ...bookingPages[0]!, id, path: "discussions", filename: name, original_filename: name, display_name: name, mime_type, size_bytes, uri: `mcp://project/prj_web/discussions/${id}` });
  mockResources.content[id] = content;
  return { resource_id: id, name, mime_type, size_bytes };
}

const kept = new Map<string, EventFile>(MOCKUPS ? [
  ...Object.entries(PICTURES).map(([name, svg], i) => [name, keep(name, "image/svg+xml", svg, 2_100_000 + i * 400_000)] as const),
  ["Terms of the photographer.pdf", keep("Terms of the photographer.pdf", "application/pdf", "%PDF-1.4", 184_000)],
] : []);

/** The files of a message, by name. None outside the mockups. */
export const filesNamed = (...names: string[]): EventFile[] => names.flatMap((n) => kept.get(n) ?? []);
