import { useMemo, useState, type RefObject } from "react";
import { Button } from "@/components/ui/button";
import { ViewerSays } from "@/components/ui/viewer";
import { saySides, ZoomFrame } from "@/components/ui/viewer-zoom";
import { svgSize, type Size } from "@/lib/fileZoom";
import { cn } from "@/lib/utils";
import { mistakeIn } from "./mistake";

/** Why there is no drawing, in the program's own words. */
export interface DrawingFailure {
  /** source: there is a mistake in the file. data: what it reads did not come. reach: the drawing did not. */
  why: "source" | "data" | "reach";
  details: string;
}

interface DrawingProps {
  /** The element the picture is placed in. */
  host: RefObject<HTMLDivElement | null>;
  testId: string;
  /** Draw it to fill its container, as a tile does, with nothing around it. */
  fit?: boolean;
  name: string;
  size: Size | null;
  /** The size it starts at. */
  starts: "wide" | "actual";
  failure: DrawingFailure | null;
  onRetry?: () => void;
}

/** What a program drew from a source: a diagram, a graph or a chart. */
export function Drawing({ host, testId, fit, name, size, starts, failure, onRetry }: DrawingProps) {
  if (fit) return <div ref={host} data-testid={testId} className="h-full w-full" />;
  return (
    <ZoomFrame name={name} size={size} starts={starts} instead={failure && <NotDrawn failure={failure} onRetry={onRetry} />} foot={size && <span>{saySides(size)}</span>}>
      {(shown) => <div ref={host} data-testid={testId} className={cn("text-foreground", size && "[&_div]:h-full [&_svg]:h-full [&_svg]:w-full")} style={shown} />}
    </ZoomFrame>
  );
}

function NotDrawn({ failure: { why, details }, onRetry }: { failure: DrawingFailure; onRetry?: () => void }) {
  if (why === "source") return <ViewerSays error title="This diagram could not be displayed" details={details}>{mistakeIn(details)} Correct the error to see the diagram.</ViewerSays>;
  const again = onRetry && <Button type="button" onClick={onRetry}>Try again</Button>;
  if (why === "data") {
    return (
      <ViewerSays error title="The data for this chart could not be loaded" details={details} actions={again}>
        The chart uses data from another file that could not be opened. You may not have access to it.
      </ViewerSays>
    );
  }
  return <ViewerSays error title="This diagram could not be displayed" details={details} actions={again}>The diagram could not be loaded. Try again in a moment.</ViewerSays>;
}

/** The size of what was drawn, read once it is in the page. */
export function useDrawnSize(host: RefObject<HTMLDivElement | null>) {
  const [size, setSize] = useState<Size | null>(null);
  const read = useMemo(() => () => {
    const svg = host.current?.querySelector("svg");
    setSize(svg ? svgSize(svg) : null);
  }, [host]);
  return { size, read, forget: useMemo(() => () => setSize(null), []) };
}
