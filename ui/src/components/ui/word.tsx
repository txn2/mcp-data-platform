import { useState } from "react";
import { GLOSSARY, type Term } from "@/lib/glossary";

/**
 * A word a person may not know. Pressing it opens the one sentence that
 * explains it, under the line, where a finger can reach it as well as a
 * pointer. Used the first time the word stands on a page.
 */
export function Word({ term, children }: { term: Term; /** The word as the sentence has it, when it is not the term itself. */ children?: string }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        type="button"
        data-variant="link"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        onKeyDown={(e) => { if (open && e.key === "Escape") { e.stopPropagation(); setOpen(false); } }}
        className="inline cursor-pointer rounded-sm underline decoration-dotted underline-offset-3 outline-none hover:text-link focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring"
      >
        {children ?? term}
      </button>
      <span role="status">
        {open && <span className="my-1 block max-w-100 rounded-md bg-selected px-2.5 py-1.5 text-sm font-normal text-foreground"><b className="font-semibold">{term}.</b> {GLOSSARY[term]}</span>}
      </span>
    </>
  );
}
