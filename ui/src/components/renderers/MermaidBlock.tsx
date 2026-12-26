import { useEffect, useRef, useId, useState } from "react";
import mermaid from "mermaid";
import DOMPurify from "dompurify";
import { TriangleAlert } from "lucide-react";
import { Say, SupportDetails } from "@/components/ui/say";
import { mistakeIn } from "./mistake";

// The mermaid diagram block lives in its own module because mermaid is the
// single heaviest dependency the markdown renderer can reach: pulling it into
// the renderer's chunk made every markdown document — the majority of which
// contain no diagram at all — pay for the diagram engine before the first
// paint. MarkdownRenderer imports this lazily, so the cost is now bounded to
// documents that actually contain a ```mermaid fence.

// DOMPurify's default FORBID_CONTENTS strips the children of `foreignObject`
// (among others). We reuse that default list but drop `foreignobject` so the
// HTML label markup mermaid places inside it survives, and drop the MathML
// elements (`math`, `mi`, `mn`, `mo`, `ms`, `mtext`) so a math label KaTeX
// rendered keeps its formula (#2144). Everything else in the list (script,
// style, iframe, ...) is still content-stripped.
const MERMAID_FORBID_CONTENTS = [
  "annotation-xml", "audio", "colgroup", "desc", "head", "iframe", "noembed",
  "noframes", "noscript", "plaintext", "script", "style", "svg", "template",
  "thead", "title", "video", "xmp",
];

/**
 * Sanitize a mermaid-rendered SVG before injecting it into the DOM.
 *
 * Mermaid v11 renders node labels with `htmlLabels: true` (the default): the
 * label text is an HTML `<span>`/`<div>` living inside an SVG `<foreignObject>`.
 * DOMPurify's `svg`-only profile dropped that HTML, so node labels rendered
 * invisible while subgraph/cluster titles (emitted as SVG `<text>`) survived
 * (issue #521). Three settings are required to keep the labels while staying
 * safe:
 *   - `USE_PROFILES.html` so the `<div>`/`<span>`/`<p>` label tags are allowed.
 *   - `ADD_TAGS: ['foreignObject']` because the svg profile disallows it.
 *   - `HTML_INTEGRATION_POINTS: { foreignobject: true }` so DOMPurify's
 *     namespace check treats foreignObject as an HTML integration point and
 *     keeps its xhtml children (it only allows `annotation-xml` by default).
 * Plus `MERMAID_FORBID_CONTENTS` so foreignObject contents are not stripped.
 * A label written as $$...$$ is MathML from KaTeX inside the foreignObject, so
 * the `mathMl` profile allows DOMPurify's MathML elements (#2144).
 * Scripts, inline event handlers (onclick/onerror/...) and links are still removed.
 */
export function sanitizeMermaidSvg(svg: string): string {
  return DOMPurify.sanitize(svg, {
    USE_PROFILES: { svg: true, svgFilters: true, html: true, mathMl: true },
    ADD_TAGS: ["foreignObject"],
    FORBID_CONTENTS: MERMAID_FORBID_CONTENTS,
    HTML_INTEGRATION_POINTS: { foreignobject: true, "annotation-xml": true },
  });
}

/** Detect whether the document is currently in dark mode. */
function isDark(): boolean {
  return document.documentElement.classList.contains("dark");
}

/** Re-initialize mermaid with the appropriate theme. */
function initMermaid() {
  mermaid.initialize({
    startOnLoad: false,
    theme: isDark() ? "dark" : "default",
    fontFamily: "ui-sans-serif, system-ui, sans-serif",
    themeVariables: isDark()
      ? {
          primaryColor: "#3b82f6",
          primaryTextColor: "#f1f5f9",
          primaryBorderColor: "#475569",
          lineColor: "#64748b",
          secondaryColor: "#1e293b",
          tertiaryColor: "#0f172a",
          background: "#0f172a",
          mainBkg: "#1e293b",
          nodeBorder: "#475569",
          clusterBkg: "#1e293b",
          clusterBorder: "#334155",
          titleColor: "#e2e8f0",
          edgeLabelBackground: "#1e293b",
          noteBkgColor: "#1e293b",
          noteTextColor: "#e2e8f0",
          noteBorderColor: "#475569",
        }
      : {
          primaryColor: "#3b82f6",
          primaryTextColor: "#1e293b",
          primaryBorderColor: "#cbd5e1",
          lineColor: "#94a3b8",
          secondaryColor: "#f1f5f9",
          tertiaryColor: "#e2e8f0",
          background: "#ffffff",
          mainBkg: "#f8fafc",
          nodeBorder: "#cbd5e1",
          clusterBkg: "#f8fafc",
          clusterBorder: "#e2e8f0",
          titleColor: "#1e293b",
          edgeLabelBackground: "#ffffff",
          noteBkgColor: "#f8fafc",
          noteTextColor: "#1e293b",
          noteBorderColor: "#cbd5e1",
        },
  });
}

initMermaid();

function MermaidBlock({ content }: { content: string }) {
  const ref = useRef<HTMLDivElement>(null);
  const id = useId().replace(/:/g, "m");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;

    // Re-init with current theme before each render
    initMermaid();

    mermaid
      .render(id, content)
      .then(({ svg }) => {
        if (!cancelled && ref.current) {
          ref.current.innerHTML = sanitizeMermaidSvg(svg);
          setError(null);
        }
      })
      .catch((err) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : "Failed to render diagram");
        }
      });

    return () => {
      cancelled = true;
    };
  }, [id, content]);

  // Listen for theme changes and re-render
  useEffect(() => {
    const observer = new MutationObserver(() => {
      initMermaid();
      mermaid
        .render(id + "t", content)
        .then(({ svg }) => {
          if (ref.current) ref.current.innerHTML = sanitizeMermaidSvg(svg);
        })
        .catch(() => {});
    });

    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["class"],
    });

    return () => observer.disconnect();
  }, [id, content]);

  if (error) {
    return (
      <div className="not-prose my-4 rounded-lg border px-4">
        <Say error small icon={TriangleAlert} title="This diagram could not be displayed" more={<SupportDetails text={error} />}>{mistakeIn(error).replace("the file", "its text")}</Say>
      </div>
    );
  }

  return (
    <div className="my-4 not-prose">
      <div
        ref={ref}
        className="flex justify-center rounded-lg border border-border bg-muted/30 p-6 overflow-x-auto"
      />
    </div>
  );
}

export default MermaidBlock;
