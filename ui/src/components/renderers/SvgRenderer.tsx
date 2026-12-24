import { useLayoutEffect, useMemo, useRef, useState } from "react";
import DOMPurify from "dompurify";
import { ZoomFrame, saySides } from "@/components/ui/viewer-zoom";
import { svgSize, type Size } from "@/lib/fileZoom";
import { ViewerEmpty, ViewerFrame } from "@/components/ui/viewer";

/** An SVG on the squares a picture stands on, so white, black and colored artwork can all be seen in both color schemes. */
export function SvgRenderer({ content, fileName }: { content: string; fileName?: string }) {
  const sanitized = useMemo(
    () => DOMPurify.sanitize(content, { USE_PROFILES: { svg: true, svgFilters: true } }),
    [content],
  );
  const host = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState<Size | null>(null);
  useLayoutEffect(() => {
    const svg = host.current?.querySelector("svg");
    setSize(svg ? svgSize(svg) : null);
  }, [sanitized]);
  const markup = useMemo(() => ({ __html: sanitized }), [sanitized]);
  const name = fileName || "Drawing";
  if (content.trim() === "") return <ViewerFrame name={name}><ViewerEmpty /></ViewerFrame>;

  return (
    <ZoomFrame name={name} size={size} backing="checked" foot={size && <span>{saySides(size)}</span>}>
      {(shown) => <div ref={host} className="[&>svg]:h-full [&>svg]:w-full" style={shown} dangerouslySetInnerHTML={markup} />}
    </ZoomFrame>
  );
}
