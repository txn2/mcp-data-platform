import { useState, type RefObject } from "react";
import { Pencil } from "lucide-react";

import type { KnowledgePage } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { PageText } from "@/pages/projects/inside/PageText";
import type { Navigate } from "../parts/KnowledgeFrame";
import { Part } from "../parts/ThingPage";
import { editPagePath } from "./address";
import { withoutTitle } from "./headings";

/** What is read under the title of a page. */
export const bodyOf = (page: KnowledgePage) => withoutTitle(page.body, page.title);

const FOLDED = 400;

/** What the page is about, in a few sentences. */
function Summary({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  if (!text) return null;
  const long = text.length > FOLDED;
  return (
    <div>
      <p className="text-base text-muted-foreground wrap-anywhere">{long && !all ? `${text.slice(0, FOLDED).replace(/\s+\S*$/, "")}…` : text}</p>
      {long && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show the whole summary"}</Button>}
    </div>
  );
}

/** The summary and the text, or that nothing is written yet. */
export function TextCard({ page, body, shown, writes, onNavigate }: { page: KnowledgePage; body: string; shown: RefObject<HTMLDivElement | null>; writes: boolean; onNavigate: Navigate }) {
  const own = writes && !page.project_id && !page.builtin && !page.vendor_catalog;
  return (
    <Part title="Text" quiet>
      <Summary text={page.summary ?? ""} />
      {body.trim()
        ? <div ref={shown}><PageText body={body} vendor={Boolean(page.vendor_catalog)} onFollow={onNavigate} /></div>
        : <><p className="text-muted-foreground">Nothing is written here yet.</p>{own && <Button type="button" className="justify-self-start" onClick={() => onNavigate(editPagePath(page.id))}><Pencil aria-hidden />Write it</Button>}</>}
    </Part>
  );
}
