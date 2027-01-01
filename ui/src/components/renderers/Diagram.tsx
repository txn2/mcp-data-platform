import { lazy, Suspense, useState } from "react";
import { ImageDown } from "lucide-react";

import { Button } from "@/components/ui/button";

// Mermaid is loaded only when a text actually contains a diagram fence.
// See MermaidBlock for why it is a separate module.
const MermaidBlock = lazy(() => import("./MermaidBlock"));

/** The diagram that a ```mermaid block of a document or a comment describes. */
export const Diagram = ({ source }: { source: string }) => (
  <Suspense fallback={<div className="my-4 h-24 rounded-lg border border-border bg-muted/30" />}>
    <MermaidBlock content={source} />
  </Suspense>
);

/** isDiagram tells a block whose code is a Mermaid diagram. */
export function isDiagram(pre: unknown): boolean {
  const code = (pre as { children?: { properties?: { className?: unknown } }[] } | undefined)?.children?.[0];
  const names = code?.properties?.className;
  return Array.isArray(names) && names.includes("language-mermaid");
}

/**
 * Whether drawing it may load a picture or a style from elsewhere: a node with
 * a picture, a label with a tag that has an attribute, as <img src>, or a style
 * with an address. A backslash can hide any. \n is a new line in a label and
 * hides nothing.
 */
export const mayLoad = (source: string) => /@\{[^]*\bimg\b|<[a-z][^>]*=|url\(|@import|image-set\(|\\(?!n)/i.test(source);

/** A diagram in what somebody wrote. One that may load a picture from elsewhere is drawn when the reader asks. */
export function AskedDiagram({ source }: { source: string }) {
  const [asked, setAsked] = useState(false);
  if (asked || !mayLoad(source)) return <Diagram source={source} />;
  return <Button type="button" variant="outline" size="xs" onClick={() => setAsked(true)}><ImageDown aria-hidden />Load the diagram, with pictures from elsewhere</Button>;
}
