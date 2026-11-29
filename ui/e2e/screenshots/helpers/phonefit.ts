import { type Page } from "@playwright/test";

/** One element whose box reaches past the screen's edge. */
export interface Offender {
  selector: string;
  text: string;
  left: number;
  right: number;
  width: number;
}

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
  /** Whether the page offers a way to open the navigation (the header's menu
   * button, or the sidebar shown). */
  navigation: boolean;
  /** Visible buttons and links smaller than 24 by 24 CSS pixels, the WCAG 2.2
   * target-size minimum, counted and the first few named, for review. */
  smallTargets: { count: number; examples: string[] };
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
      if (document.querySelector('[aria-label="Open navigation"]')) return true;
      return Array.from(document.querySelectorAll("nav")).some((n) => n.getBoundingClientRect().width > 0);
    }

    function smallTargets() {
      const examples: string[] = [];
      let count = 0;
      for (const el of Array.from(document.querySelectorAll("main button, main a[href], main [role=button], header button"))) {
        const r = el.getBoundingClientRect();
        if (!visible(el, r) || r.right < 0 || r.left > vw || (r.width >= 24 && r.height >= 24)) continue;
        count++;
        if (examples.length < 6) {
          const text = (el.textContent ?? el.getAttribute("aria-label") ?? "").trim().slice(0, 30);
          examples.push(`${describe(el)} ${Math.round(r.width)}x${Math.round(r.height)} "${text}"`);
        }
      }
      return { count, examples };
    }

    // The element walk is the costly part, so it runs only to explain a page
    // that does scroll sideways.
    const overflowing = pageOverflow();
    return {
      pageOverflow: overflowing,
      dialogsTooWide: dialogsTooWide(),
      offenders: overflowing.length > 0 ? offenders() : [],
      navigation: navigation(),
      smallTargets: smallTargets(),
    };
  });
}
