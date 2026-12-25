import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { useBodyRefs } from "@/components/knowledge/useBodyRefs";
import { cn } from "@/lib/utils";
import type { Navigate } from "../words";
import { followOnClick } from "./trail";

/** The text of a page read inside a project. Its links go through `onFollow`, however they are written. */
export function PageText({ body, vendor, small = false, onFollow }: { body: string; vendor?: boolean; /** On a page that is about more than this text. */ small?: boolean; onFollow: Navigate }) {
  const refs = useBodyRefs(body);
  return (
    <div onClick={followOnClick(onFollow)} className={cn("[&_:is(h1,h2,h3)]:mb-1.5 [&_:is(h1,h2,h3):first-child]:mt-0", small ? "[&_:is(h1,h2,h3)]:mt-3 [&_:is(h1,h2,h3)]:text-sm" : "[&_:is(h1,h2,h3)]:mt-5 [&_:is(h1,h2)]:text-base [&_h3]:text-sm")}>
      <MarkdownRenderer content={body} refs={refs} bare onNavigate={onFollow} vendor={vendor} />
    </div>
  );
}
