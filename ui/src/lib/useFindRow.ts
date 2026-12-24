import { useRef, useState, type RefObject } from "react";
import type { EditorView } from "@codemirror/view";

import { endSearch, lookFor, replaceEvery, replaceHere, stepSearch, type Search } from "./documentSearch";
import { plural } from "./values";

const NOTHING: Search = { words: "", places: [], at: 0 };

/** The row that finds words in an editor. Closing it gives the cursor back to the text, or to its button where the text can only be read. */
export function useFindRow(viewRef: RefObject<EditorView | null>, canWrite: boolean, say: (words: string) => void) {
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState<Search>(NOTHING);
  const boxRef = useRef<HTMLDivElement>(null);
  const buttonRef = useRef<HTMLButtonElement>(null);
  const withView = <T,>(run: (view: EditorView) => T) => (viewRef.current ? run(viewRef.current) : undefined);
  const show = () => {
    setOpen(true);
    boxRef.current?.querySelector<HTMLInputElement>("input[type=search]")?.select();
  };
  const hide = () => {
    withView(endSearch);
    setOpen(false);
    if (canWrite) viewRef.current?.focus();
    else buttonRef.current?.focus();
  };
  return {
    open, search, setSearch, boxRef, buttonRef, show, hide,
    look: (words: string) => withView((view) => lookFor(view, words)),
    step: (by: 1 | -1) => withView((view) => stepSearch(view, by)),
    replace: (text: string, every: boolean) => withView((view) => {
      if (every) say(`Replaced ${plural(replaceEvery(view, text), "match", "matches")}`);
      else replaceHere(view, text);
    }),
  };
}
