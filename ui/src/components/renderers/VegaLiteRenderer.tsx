import { useEffect, useRef, useState } from "react";
import type { LoggerInterface } from "vega";
import embed, { type Result, type VisualizationSpec } from "vega-embed";
import { expressionInterpreter } from "vega-interpreter";
import { Drawing, useDrawnSize, type DrawingFailure } from "./Drawing";
import { usePageDark } from "./pageDark";
import { refsOnlyLoader } from "./vegaLoader";

interface Props {
  content: string;
  fileName?: string;
  /** Draw the chart to fill its container, as a tile does. */
  fit?: boolean;
  /** The color scheme to draw in; the page's own when omitted. */
  dark?: boolean;
  /** Called with "" once the chart is drawn, or with why it is not. */
  onDrawn?: (reason: string) => void;
}

/** Vega's warning level, the level its loader reports a refused load at. */
const WARN = 2;

/**
 * A logger that keeps every load Vega reports failing, so a chart missing its
 * data says why instead of drawing empty axes. Anything else goes to the
 * console as Vega would have sent it.
 */
function collectingLogger(failures: string[]): LoggerInterface {
  let current = WARN;
  const text = (args: unknown[]) => args.map((a) => (a instanceof Error ? a.message : String(a))).join(" ");
  const self: LoggerInterface = {
    level(level?: number) {
      if (level === undefined) return current;
      current = level;
      return self;
    },
    error(...args: unknown[]) {
      failures.push(text(args));
      return self;
    },
    warn(...args: unknown[]) {
      if (String(args[0]).startsWith("Loading failed")) failures.push(text(args));
      else console.warn(...args);
      return self;
    },
    info() {
      return self;
    },
    debug() {
      return self;
    },
  };
  return self;
}

/**
 * A Vega-Lite specification, drawn (#2296).
 *
 * Three things keep a spec from doing more than drawing:
 *   - expressions are interpreted (vega-interpreter, `ast: true`), never
 *     compiled with the Function constructor, so the share page's policy needs
 *     no 'unsafe-eval';
 *   - every load goes through refsOnlyLoader, which loads only a declared
 *     reference and follows no link;
 *   - the embed's action menu is off, so nothing posts the spec elsewhere.
 */
export function VegaLiteRenderer({ content, fileName, fit, dark, onDrawn }: Props) {
  const host = useRef<HTMLDivElement>(null);
  const [failure, setFailure] = useState<DrawingFailure | null>(null);
  const [tries, setTries] = useState(0);
  const { size, read, forget } = useDrawnSize(host);
  // The page's own scheme, unless the caller chose one.
  const page = usePageDark();
  const scheme = dark ?? page;

  useEffect(() => {
    const el = host.current;
    if (!el) return;
    let cancelled = false;
    let result: Result | undefined;
    setFailure(null);
    // A chart as wide as its container measures it, so the last size is let go.
    forget();

    let spec: VisualizationSpec;
    try {
      spec = JSON.parse(content) as VisualizationSpec;
    } catch (err) {
      const reason = `the spec is not valid JSON: ${err instanceof Error ? err.message : String(err)}`;
      setFailure({ why: "source", details: reason });
      onDrawn?.(`the chart could not be drawn: ${reason}`);
      return;
    }

    const failures: string[] = [];
    embed(el, spec, {
      mode: "vega-lite",
      renderer: "svg",
      actions: false,
      ast: true,
      expr: expressionInterpreter,
      loader: refsOnlyLoader(),
      theme: scheme ? "dark" : undefined,
      config: { background: "transparent" },
      logger: collectingLogger(failures),
    })
      .then((r) => {
        result = r;
        if (cancelled) {
          r.finalize();
          return;
        }
        // Vega calls the group around the marks a symbol, which needs a name; each mark in it has its own.
        el.querySelectorAll('[role="graphics-symbol"][aria-roledescription$="mark container"]').forEach((g) => g.setAttribute("role", "graphics-object"));
        if (fit) {
          const svg = el.querySelector("svg");
          svg?.setAttribute("width", "100%");
          svg?.setAttribute("height", "100%");
        }
        if (failures.length > 0) {
          const reason = `data could not be loaded: ${failures.join("; ")}`;
          setFailure({ why: "data", details: reason });
          onDrawn?.(`the chart could not be drawn: ${reason}`);
          return;
        }
        read();
        onDrawn?.("");
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        const reason = err instanceof Error ? err.message : String(err);
        setFailure({ why: "source", details: reason });
        onDrawn?.(`the chart could not be drawn: ${reason}`);
      });
    return () => {
      cancelled = true;
      result?.finalize();
    };
  }, [content, fit, scheme, onDrawn, read, forget, tries]);

  return <Drawing host={host} testId="vegalite-drawing" fit={fit} name={fileName || "Chart"} size={size} starts="actual" failure={failure} onRetry={() => setTries((n) => n + 1)} />;
}
