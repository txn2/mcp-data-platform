import type { TextQuoteAnchor } from "@/api/portal/types";

// The passages of the item beside the panel: finding the one a thread is
// about, and letting a reader choose one by pressing it. Every place that draws
// an item's text says so with data-feedback-anchorable.

const TEXTS = "[data-feedback-anchorable]";
/** What reads as one passage. */
const BLOCKS = "p, li, h1, h2, h3, h4, h5, h6, blockquote, td, th, pre, figcaption, dt, dd";

const CONTEXT = 32;
/** The longest passage that is quoted. */
export const LONGEST_QUOTE = 400;

/** A passage to keep: its words, and a little of what stands around them. */
export function quoteFrom(container: Element, text: string): TextQuoteAnchor | null {
  const exact = text.trim().slice(0, LONGEST_QUOTE);
  if (!exact) return null;
  const full = container.textContent ?? "";
  const at = full.indexOf(exact);
  const prefix = at < 0 ? "" : full.slice(Math.max(0, at - CONTEXT), at);
  const suffix = at < 0 ? "" : full.slice(at + exact.length, at + exact.length + CONTEXT);
  return { type: "text_quote", exact, ...(prefix ? { prefix } : {}), ...(suffix ? { suffix } : {}) };
}

/** The passages that can be pressed, each once: a paragraph in a list item is that item. */
export function passages(): HTMLElement[] {
  return [...document.querySelectorAll<HTMLElement>(TEXTS)]
    .flatMap((text) => [...text.querySelectorAll<HTMLElement>(BLOCKS)])
    .filter((el) => el.textContent?.trim() && !el.parentElement?.closest(BLOCKS));
}

/** Every text node under an element, with where each begins in its text. */
function textNodes(root: Node): { node: Text; from: number }[] {
  const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  const out: { node: Text; from: number }[] = [];
  let from = 0;
  while (walk.nextNode()) {
    const node = walk.currentNode as Text;
    out.push({ node, from });
    from += node.data.length;
  }
  return out;
}

/** Where a quote stands in a text: beside the words it was kept with, if it is there more than once. */
export function placeOf(full: string, quote: TextQuoteAnchor): number {
  const first = full.indexOf(quote.exact);
  if (first < 0) return -1;
  for (let at = first; at >= 0; at = full.indexOf(quote.exact, at + 1)) {
    const before = !quote.prefix || full.slice(0, at).endsWith(quote.prefix);
    const after = !quote.suffix || full.startsWith(quote.suffix, at + quote.exact.length);
    if (before && after) return at;
  }
  return first;
}

/** Where a quote is on the page, or null when it is not there. */
export function findPassage(quote: TextQuoteAnchor): Range | null {
  for (const text of document.querySelectorAll(TEXTS)) {
    const at = placeOf(text.textContent ?? "", quote);
    if (at < 0) continue;
    const nodes = textNodes(text);
    const holding = (place: number) => [...nodes].reverse().find((n) => n.from <= place);
    const start = holding(at);
    const end = holding(at + quote.exact.length - 1);
    if (!start || !end) continue;
    const range = document.createRange();
    range.setStart(start.node, at - start.from);
    range.setEnd(end.node, at + quote.exact.length - end.from);
    return range;
  }
  return null;
}

/**
 * Whether the page shows a written document in full, so that a quote which is
 * not found in it is really gone. A table or a file may draw only a part.
 */
export function showsWholeText(): boolean {
  const texts = [...document.querySelectorAll(TEXTS)];
  return texts.length === 1 && texts[0]!.matches("article, .prose, :has(.prose)") && Boolean(texts[0]!.textContent?.trim());
}

/** Lets one passage be pressed, by mouse, finger or keyboard. Returns what stops it. */
export function choosePassage(onChoose: (quote: TextQuoteAnchor) => void, onCancel: () => void): () => void {
  const blocks = passages();
  const undo = blocks.map((el) => {
    const had = ["tabindex", "role", "style"].map((name) => [name, el.getAttribute(name)] as const);
    el.setAttribute("tabindex", "0");
    el.setAttribute("role", "button");
    el.style.cursor = "pointer";
    el.style.outline = "1px solid var(--color-primary)";
    el.style.outlineOffset = "3px";
    return () => had.forEach(([name, value]) => (value === null ? el.removeAttribute(name) : el.setAttribute(name, value)));
  });
  const choose = (e: Event) => {
    const el = blocks.find((b) => b.contains(e.target as Node));
    if (!el) return;
    // A link inside the passage is not followed.
    e.preventDefault();
    e.stopPropagation();
    const quote = quoteFrom(el.closest(TEXTS)!, el.textContent ?? "");
    if (quote) onChoose(quote);
  };
  const press = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onCancel();
    } else if (e.key === "Enter" || e.key === " ") choose(e);
  };
  document.addEventListener("click", choose, true);
  document.addEventListener("keydown", press, true);
  blocks.find((b) => b.getBoundingClientRect().bottom >= 0)?.focus({ preventScroll: true });
  return () => {
    document.removeEventListener("click", choose, true);
    document.removeEventListener("keydown", press, true);
    undo.forEach((u) => u());
  };
}
