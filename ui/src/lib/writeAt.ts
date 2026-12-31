import { flushSync } from "react-dom";

/**
 * Changes the text of a box and puts the cursor where the change leaves it, at
 * once: a letter that is typed right after lands there. Moved a frame later, the
 * cursor would end up in front of that letter, and what follows with it.
 */
export function writeAt(area: HTMLTextAreaElement | null | undefined, write: () => void, from: number, to = from): void {
  flushSync(write);
  area?.setSelectionRange(from, to);
}
