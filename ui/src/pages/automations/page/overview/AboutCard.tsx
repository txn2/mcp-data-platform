import { useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { Reading } from "@/components/ui/document";
import { DocumentCard } from "@/components/ui/document-parts";
import { Note } from "@/components/ui/say";
import { formatBytes } from "@/lib/format";
import { bytesOf, headingsOf, LONG_TEXT } from "../../about/aboutText";
import type { One } from "../useOne";

const MANY = 3;
const HEADINGS = "h1, h2, h3, h4";

const none = (library: boolean, can: boolean) => {
  if (!can) return "No description yet.";
  return library ? "No description yet. Write what its functions do, so that others can use it without reading the code." : "No description yet. Write what it does and for whom, so that others can find and use it.";
};

/** The headings of a long text, each of which leads there. */
function Headings({ text, body }: { text: string; body: React.RefObject<HTMLDivElement | null> }) {
  const [open, setOpen] = useState(false);
  const heads = headingsOf(text);
  if (heads.length <= MANY) return null;
  const go = (i: number) => {
    const at = body.current?.querySelectorAll<HTMLElement>(HEADINGS)[i];
    if (!at) return;
    at.tabIndex = -1;
    at.focus({ preventScroll: true });
    at.scrollIntoView({ block: "start" });
  };
  return (
    <div>
      <Button type="button" variant="link" className="px-0" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide the headings" : `Show the ${heads.length} headings`}</Button>
      {open && <ul className="border-l pl-3">{heads.map((h, i) => <li key={i}><Button type="button" variant="link" wrap className="px-0 text-left font-normal" onClick={() => go(i)}>{h}</Button></li>)}</ul>}
    </div>
  );
}

/** What it does and for whom, in the words of its owner. */
export function AboutCard({ one: { row, full, can }, onEdit }: { one: One; onEdit: () => void }) {
  const body = useRef<HTMLDivElement>(null);
  const text = full.contract.description ?? "";
  const size = bytesOf(text);
  return (
    <DocumentCard title="About" tools={can && <Button type="button" variant="ghost" aria-label={text ? "Edit name, description, category and tags" : undefined} onClick={onEdit}>{text ? "Edit" : "Write a description"}</Button>}>
      {text ? (
        <div ref={body} className="grid grid-cols-[minmax(0,1fr)] gap-2">
          <Headings text={text} body={body} />
          <Reading text={text} />
          {can && size >= LONG_TEXT && <Note title={`This description is long, ${formatBytes(size)}.`}>Move background information to a Knowledge page and link to it here.</Note>}
        </div>
      ) : <p className="text-muted-foreground">{none(row.library, can)}</p>}
    </DocumentCard>
  );
}
