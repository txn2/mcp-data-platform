import { type Page } from "@playwright/test";

/** One element whose box reaches past the screen's edge. */
export interface Offender {
  selector: string;
  text: string;
  left: number;
  right: number;
  width: number;
}

/** What is looked for on every page. "smallTarget": something to press under 44
 * by 44 pixels, links inside a sentence excepted. "smallText": text under 12
 * pixels. "table": a table still drawn as one, unless it says it is a grid of
 * data. "hiddenAction": a table row whose buttons are all past the edge. */
export type Look = "smallTarget" | "smallText" | "table" | "hiddenAction";

/** What the phone-width pass reads from a page (#2463). */
export interface PhoneFit {
  /** The page-level scroll containers (the document, the body, the portal's
   * main area) that scroll sideways, with their widths. Empty when none does. */
  pageOverflow: Array<{ container: string; scrollWidth: number; clientWidth: number }>;
  /** Open dialogs and drawers wider than the screen. */
  dialogsTooWide: Array<{ selector: string; width: number }>;
  /** The outermost elements that reach past the screen's edge without a box
   * of their own that scrolls or clips them: what makes the page scroll. */
  offenders: Offender[];
  /** Whether the page offers a way to open the navigation: the bar of sections
   * shown. */
  navigation: boolean;
  /** What a page rebuilt for the new look has none of (#3268), the first few
   * of each named. PHONE marks those asked only below 768 pixels. */
  found: Record<Look, string[]>;
}

/** measurePhoneFit reads what makes a page fit, or not fit, a phone's width.
 * The reading runs in the page; each part is its own function there. */
export async function measurePhoneFit(page: Page): Promise<PhoneFit> {
  return page.evaluate(() => {
    const vw = document.documentElement.clientWidth;

    function label(node: Element): string {
      const testid = node.getAttribute("data-testid");
      if (testid) return `[data-testid=${testid}]`;
      const aria = node.getAttribute("aria-label");
      if (aria) return `[aria-label="${aria.slice(0, 30)}"]`;
      if (typeof node.className !== "string" || !node.className) return "";
      return "." + node.className.split(/\s+/).filter(Boolean).slice(0, 4).join(".");
    }

    function describe(el: Element): string {
      const parts: string[] = [];
      for (let node: Element | null = el, i = 0; node && i < 3; i++, node = node.parentElement) {
        parts.unshift(node.tagName.toLowerCase() + label(node));
      }
      return parts.join(" > ");
    }

    function visible(el: Element, r: DOMRect): boolean {
      if (r.width < 2 || r.height < 2) return false;
      const style = getComputedStyle(el);
      return style.visibility !== "hidden" && style.display !== "none" && style.opacity !== "0";
    }

    // An element is clipped when a box between it and the page scrolls or
    // hides its overflow: a table in its own scrolling box is the design.
    function clipped(el: Element): boolean {
      for (let a = el.parentElement; a && a !== document.body; a = a.parentElement) {
        if (a.tagName === "MAIN") return false;
        const style = getComputedStyle(a);
        if (style.overflowX !== "visible" && style.overflowX !== "") return true;
        if (style.position === "fixed") return false;
      }
      return false;
    }

    function pastTheEdge(el: Element, r: DOMRect): boolean {
      if (r.right <= vw + 1 && r.left >= -1) return false;
      return visible(el, r) && !clipped(el) && getComputedStyle(el).position !== "fixed";
    }

    function pageOverflow() {
      const containers: Array<[string, Element]> = [
        ["html", document.documentElement],
        ["body", document.body],
        ...Array.from(document.querySelectorAll("main")).map((m) => ["main", m] as [string, Element]),
      ];
      return containers
        .filter(([, el]) => el.scrollWidth > el.clientWidth + 1)
        .map(([container, el]) => ({ container, scrollWidth: el.scrollWidth, clientWidth: el.clientWidth }));
    }

    function offenders() {
      const out: Array<{ selector: string; text: string; left: number; right: number; width: number }> = [];
      const seen = new Set<Element>();
      for (const el of Array.from(document.body.querySelectorAll("*"))) {
        const r = el.getBoundingClientRect();
        if (!pastTheEdge(el, r)) continue;
        // Only the outermost: a child of an offender is the same problem.
        const inner = Array.from(seen).some((s) => s.contains(el));
        seen.add(el);
        if (inner) continue;
        out.push({
          selector: describe(el),
          text: (el.textContent ?? "").trim().replace(/\s+/g, " ").slice(0, 60),
          left: Math.round(r.left),
          right: Math.round(r.right),
          width: Math.round(r.width),
        });
        if (out.length >= 12) break;
      }
      return out;
    }

    function dialogsTooWide() {
      return Array.from(
        document.querySelectorAll('[role="dialog"], [role="alertdialog"], [data-slot="sheet-content"], [data-slot="popover-content"]'),
      )
        .map((el) => ({ el, r: el.getBoundingClientRect() }))
        .filter(({ el, r }) => visible(el, r) && (r.width > vw + 1 || r.left < -1 || r.right > vw + 1))
        .map(({ el, r }) => ({ selector: describe(el), width: Math.round(r.width) }));
    }

    function navigation(): boolean {
      return Array.from(document.querySelectorAll("nav")).some((n) => n.getBoundingClientRect().width > 0);
    }

    /** The first few of what a look finds, named. */
    const named = (els: Element[]) => els.slice(0, 6).map((el) => {
      const r = el.getBoundingClientRect();
      const text = (el.textContent?.trim() || el.getAttribute("aria-label") || "").replace(/\s+/g, " ").slice(0, 30);
      return `${describe(el)} ${Math.round(r.width)}x${Math.round(r.height)} "${text}"`;
    });
    const shown = (selector: string) => Array.from(document.querySelectorAll(selector)).filter((el) => visible(el, el.getBoundingClientRect()));

    /** A link among words, which cannot be made taller without spreading the lines. */
    function inSentence(el: Element): boolean {
      if (el.tagName !== "A" && el.getAttribute("data-variant") !== "link") return false;
      const words = (el.parentElement?.textContent ?? "").trim().length - (el.textContent ?? "").trim().length;
      return getComputedStyle(el).display.startsWith("inline") && words > 0;
    }

    /** Where a press lands: a box's label is pressed with it, and an ::after may reach past the element. */
    function pressed(el: Element): { width: number; height: number } {
      const box = (el.closest("label") ?? el).getBoundingClientRect();
      const after = getComputedStyle(el, "::after");
      const grown = (own: number, more: string) => (after.content === "none" || after.position !== "absolute" ? own : Math.max(own, parseFloat(more) || 0));
      return { width: grown(box.width, after.width), height: grown(box.height, after.height) };
    }

    function smallTargets(): Element[] {
      const pressable = "button, a[href], input:not([type=hidden]), select, textarea, summary, [role=button], [role=tab], [role=checkbox], [role=switch], [role=menuitem]";
      return shown(pressable).filter((el) => {
        const r = el.getBoundingClientRect();
        if (r.right < 0 || r.left > vw || el.closest("[aria-hidden=true], [inert]") || inSentence(el)) return false;
        const { width, height } = pressed(el);
        return width < 43.5 || height < 43.5;
      });
    }

    function smallText(): Element[] {
      const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
      const found = new Set<Element>();
      while (walk.nextNode()) {
        const el = walk.currentNode.parentElement;
        // A drawing is scaled as a whole, and a count on an icon is said in the button's name.
        if (!el || !walk.currentNode.textContent?.trim() || el.closest("svg, [aria-hidden=true], .sr-only, script, style, noscript")) continue;
        if (parseFloat(getComputedStyle(el).fontSize) < 11.9 && visible(el, el.getBoundingClientRect())) found.add(el);
      }
      return Array.from(found);
    }

    // A table whose rows became cards is not drawn as one anymore.
    const tables = shown("table").filter((t) => !t.closest("[data-grid]") && getComputedStyle(t).display !== "block");
    const hiddenActions = () =>
      tables.flatMap((t) => Array.from(t.querySelectorAll("tbody tr"))).filter((row) => {
        const buttons = Array.from(row.querySelectorAll("button, a[href]"));
        return buttons.length > 0 && buttons.every((b) => b.getBoundingClientRect().left > vw - 8);
      });
    const phone = vw < 768;

    // The element walk is the costly part, so it runs only to explain a page
    // that does scroll sideways.
    const overflowing = pageOverflow();
    return {
      pageOverflow: overflowing,
      dialogsTooWide: dialogsTooWide(),
      offenders: overflowing.length > 0 ? offenders() : [],
      navigation: navigation(),
      found: {
        smallTarget: phone ? named(smallTargets()) : [],
        smallText: named(smallText()),
        table: phone ? named(tables) : [],
        hiddenAction: phone ? named(hiddenActions()) : [],
      },
    };
  });
}
