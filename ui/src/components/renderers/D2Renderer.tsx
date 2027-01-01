import { useEffect, useRef, useState } from "react";
import { withSession } from "@/lib/desktopApp";
import { Drawing, useDrawnSize, type DrawingFailure } from "./Drawing";
import { usePageDark } from "./pageDark";
import { cleanD2Svg, drawingURL } from "./d2Svg";

interface Props {
  /** The asset's content route; the drawing is read from it with ?render=svg. */
  contentUrl?: string;
  /** The source, which keys a fresh drawing when it is saved anew. */
  content: string;
  fileName?: string;
  /** Draw to fill the container rather than at the drawing's own size. */
  fit?: boolean;
  /** Called with "" once the drawing is placed, or with why it is not. */
  onDrawn?: (reason: string) => void;
}

/** The platform read the source and would not draw it. */
class Refused extends Error {}

/**
 * A D2 diagram, drawn (#2302).
 *
 * The platform renders the saved source to SVG (D2's browser build cannot run
 * under the share viewer's policy), in the page's light or dark scheme, and
 * the drawing is cleaned (d2Svg) and placed as nodes, never as markup. It is
 * the saved source's drawing: an edit is drawn once it is saved.
 */
export function D2Renderer({ contentUrl, content, fileName, fit, onDrawn }: Props) {
  const host = useRef<HTMLDivElement>(null);
  const [failure, setFailure] = useState<DrawingFailure | null>(null);
  const dark = usePageDark();
  const [tries, setTries] = useState(0);
  const { size, read } = useDrawnSize(host);

  useEffect(() => {
    if (!contentUrl) {
      setFailure({ why: "reach", details: "the diagram has no address to be drawn from" });
      onDrawn?.("the diagram has no address to be drawn from");
      return;
    }
    let cancelled = false;
    setFailure(null);
    withSession(() => fetch(drawingURL(contentUrl, dark), { credentials: "same-origin" }))
      .then(async (res) => {
        const text = await res.text();
        if (!res.ok) {
          let detail = text;
          try {
            detail = (JSON.parse(text) as { detail?: string }).detail ?? text;
          } catch {
            // A body that is not a problem document is shown as it is.
          }
          const reason = detail || `the platform answered ${res.status}`;
          throw res.status === 422 ? new Refused(reason) : new Error(reason);
        }
        return text;
      })
      .then((text) => {
        if (cancelled || !host.current) return;
        const svg = cleanD2Svg(text, window.location.origin);
        if (fit) {
          svg.setAttribute("width", "100%");
          svg.setAttribute("height", "100%");
          svg.setAttribute("preserveAspectRatio", "xMidYMid meet");
        }
        host.current.replaceChildren(document.importNode(svg, true));
        read();
        onDrawn?.("");
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        const reason = err instanceof Error ? err.message : String(err);
        setFailure({ why: err instanceof Refused ? "source" : "reach", details: reason });
        onDrawn?.(`the diagram could not be drawn: ${reason}`);
      });
    return () => {
      cancelled = true;
    };
  }, [contentUrl, content, fit, onDrawn, read, tries, dark]);

  return (
    <Drawing
      host={host}
      testId="d2-drawing"
      fit={fit}
      name={fileName || "Diagram"}
      size={size}
      starts="wide"
      failure={failure}
      onRetry={contentUrl ? () => setTries((n) => n + 1) : undefined}
    />
  );
}
