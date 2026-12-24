import { useEffect, useRef, useState } from "react";
import { Graphviz } from "@hpcc-js/wasm-graphviz";
import { Drawing, useDrawnSize } from "./Drawing";
import { cleanGraphvizSvg, dotEngine } from "./graphvizSvg";

/** The Graphviz engine, compiled once per page and shared by every drawing. */
let engine: Promise<Graphviz> | undefined;

function loadGraphviz(): Promise<Graphviz> {
  engine ??= Graphviz.load();
  return engine;
}

interface Props {
  content: string;
  fileName?: string;
  /**
   * Draw the graph to fill its container, as a tile does, rather than at its
   * own size.
   */
  fit?: boolean;
  /** Called with "" once the graph is drawn, or with why it is not. */
  onDrawn?: (reason: string) => void;
}

/**
 * A Graphviz DOT source, drawn (#2303).
 *
 * The layout runs in the browser with Graphviz compiled to WebAssembly, laid
 * out by the engine the source names (dot unless it says otherwise). The SVG
 * it writes is cleaned before it is placed in the page (graphvizSvg), and is
 * placed as nodes, never as markup.
 */
export function GraphvizRenderer({ content, fileName, fit, onDrawn }: Props) {
  const host = useRef<HTMLDivElement>(null);
  const [error, setError] = useState<string | null>(null);
  const { size, read } = useDrawnSize(host);

  useEffect(() => {
    let cancelled = false;
    setError(null);
    loadGraphviz()
      .then((gv) => {
        if (cancelled || !host.current) return;
        const svg = cleanGraphvizSvg(gv.layout(content, "svg", dotEngine(content)));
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
        setError(reason);
        onDrawn?.(`the graph could not be drawn: ${reason}`);
      });
    return () => {
      cancelled = true;
    };
  }, [content, fit, onDrawn, read]);

  return <Drawing host={host} testId="graphviz-drawing" fit={fit} name={fileName || "Diagram"} size={size} starts="wide" failure={error ? { why: "source", details: error } : null} />;
}
