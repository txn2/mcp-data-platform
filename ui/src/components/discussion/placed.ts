import { canDraw } from "@/lib/file";
import { canonRef } from "@/lib/refScheme";
import type { Ready } from "./attachments";

// A picture that stands in the text of a message (#3731). The text names the
// file, and the file goes with the message like any other.

const REF = "mcp:resource:";
const PICTURE = /!\[[^\]\n]*\]\(([a-z][a-z0-9-]*:resource:[\w-]+)\)/g;
const words = (name: string) => name.replace(/[[\]\\\n]/g, "");

const holds = (name: string, n: number) => `![Uploading ${words(name)}${n > 1 ? ` (${n})` : ""}…]()`;
const HELD = /!\[Uploading [^\]\n]*…\]\(\)(?:\n\n)?/g;

/** What stands in the text while a picture is on its way. `taken` holds those of other pictures: each has its own, also of one name. */
export function holdFor(name: string, taken: string): string {
  for (let n = 1; ; n++) if (!taken.includes(holds(name, n))) return holds(name, n);
}

export const placed = (f: Pick<Ready, "id" | "name">) => `![${words(f.name)}](${REF}${f.id})`;

export const isPicture = (name: string) => canDraw(name);

/** The file an address in a text names, written under any scheme of this platform. */
export function placedId(address = ""): string | undefined {
  const ref = canonRef(address);
  const id = ref.startsWith(REF) ? ref.slice(REF.length) : "";
  return /^[\w-]+$/.test(id) ? id : undefined;
}

/** The files that stand in a text, by id. */
export const placedIn = (text = ""): Set<string> => new Set([...text.matchAll(PICTURE)].flatMap((m) => placedId(m[1]) ?? []));

/** Puts pictures, or what stands for them, on lines of their own at a place in the text. */
export function placeAt(text: string, at: number, pictures: string[]): { text: string; at: number } {
  const before = text.slice(0, at);
  const lead = before === "" || before.endsWith("\n\n") ? "" : before.endsWith("\n") ? "\n" : "\n\n";
  const put = `${lead}${pictures.join("\n\n")}\n\n`;
  return { text: before + put + text.slice(at).trimStart(), at: at + put.length };
}

/** The text once some of its pictures are there. */
export const settled = (text: string, arrived: Ready[]) => arrived.reduce((t, f) => (f.held ? t.replace(f.held, () => placed(f)) : t), text);

/** The text without what stood for a picture. */
export const without = (text: string, held?: string) => (held ? text.replace(text.includes(`${held}\n\n`) ? `${held}\n\n` : held, "") : text);

/** Whether the text still waits for a picture. */
export const isWaiting = (text: string) => text.search(HELD) >= 0;

/** A text without the places of pictures that never arrived. */
export const arrivedOnly = (text: string) => text.replace(HELD, "");

/** A text without the pictures that are gone. */
export function withoutFiles(text: string, gone: Pick<Ready, "id">[]): string {
  const ids = new Set(gone.map((f) => f.id));
  return ids.size === 0 ? text : text.replace(new RegExp(`${PICTURE.source}(?:\\n\\n)?`, "g"), (all, address: string) => (ids.has(placedId(address) ?? "") ? "" : all));
}
