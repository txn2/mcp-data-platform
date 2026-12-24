import * as React from "react";
import { ArrowDown, ArrowUp, TriangleAlert, X } from "lucide-react";

import type { Mistake } from "@/lib/documentMistakes";
import { MOST_FOUND, type Search } from "@/lib/documentSearch";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { Button, IconButton, type ButtonProps } from "./button";
import { boxClass } from "./field";

/** A button in the row above an editor. Its icon is left out on a phone, where the row is short. */
export function BarButton({ className, ...props }: ButtonProps) {
  return <Button type="button" variant="ghost" className={cn("max-md:px-2.25 max-md:[&_svg]:hidden aria-expanded:bg-selected aria-expanded:text-link aria-pressed:bg-selected aria-pressed:text-link", className)} {...props} />;
}

/** The row of actions above an editor. */
export function EditorBar({ label, children }: { label: string; children: React.ReactNode }) {
  return <div role="group" aria-label={label} className="flex flex-none items-center gap-0.5 overflow-x-auto border-b px-2 py-1">{children}</div>;
}

function sayFound({ words, places, at }: Search) {
  if (!words) return "";
  if (places.length === 0) return "Not found";
  return `${sayCount(at + 1)} of ${places.length >= MOST_FOUND ? `${sayCount(MOST_FOUND)} or more` : sayCount(places.length)}`;
}

interface FindRowProps {
  search: Search;
  onLook: (words: string) => void;
  onStep: (by: 1 | -1) => void;
  onClose: () => void;
  /** Leave it out where the text can only be read. */
  onReplace?: (text: string, every: boolean) => void;
}

/** Finding words in an editor, and replacing them. */
export function FindRow({ search, onLook, onStep, onClose, onReplace }: FindRowProps) {
  const [text, setText] = React.useState("");
  const none = search.places.length === 0;
  const key = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onClose();
    }
  };
  const enter = (e: React.KeyboardEvent) => {
    if (e.key !== "Enter") return;
    e.preventDefault();
    onStep(e.shiftKey ? -1 : 1);
  };
  const field = cn(boxClass, "min-w-0 flex-[1_1_8rem] md:max-w-52.5 [&::-webkit-search-cancel-button]:hidden");
  return (
    <div role="search" onKeyDown={key} className="flex flex-none flex-wrap items-center gap-1.5 border-b bg-background px-3.5 py-2">
      <input autoFocus type="search" className={field} aria-label="Find in this file" placeholder="Find in this file" onChange={(e) => onLook(e.target.value)} onKeyDown={enter} />
      <span role="status" className="text-muted-foreground">{sayFound(search)}</span>
      <IconButton label="Previous match" disabled={none} onClick={() => onStep(-1)}><ArrowUp aria-hidden /></IconButton>
      <IconButton label="Next match" disabled={none} onClick={() => onStep(1)}><ArrowDown aria-hidden /></IconButton>
      <IconButton label="Close find" onClick={onClose}><X aria-hidden /></IconButton>
      {onReplace && (
        <>
          <input className={field} aria-label="Replace with" placeholder="Replace with" value={text} onChange={(e) => setText(e.target.value)} />
          <Button type="button" variant="outline" disabled={none} onClick={() => onReplace(text, false)}>Replace</Button>
          <Button type="button" variant="outline" disabled={none} onClick={() => onReplace(text, true)}>Replace all</Button>
        </>
      )}
    </div>
  );
}

export interface EditorSaying {
  text: string;
  /** It did not work, so it is read out at once. */
  failed?: boolean;
}

interface StripProps {
  mistake: Mistake | null;
  onGo: (line: number) => void;
  goRef?: React.Ref<HTMLButtonElement>;
  saying: EditorSaying | null;
  /** "Python · 20 lines · 580 B" */
  about: string;
  /** Said beside a mouse only: a phone has no Tab key. */
  keys?: string;
}

/** What is true of the text below an editor: its mistake, what was just done, how much it is. */
export function EditorStrip({ mistake, onGo, goRef, saying, about, keys }: StripProps) {
  return (
    <div className="flex min-h-control flex-none flex-wrap items-center gap-x-2 gap-y-1 border-t px-3.5 py-1 text-muted-foreground">
      <span role="status" className="min-w-0 wrap-anywhere">
        {mistake ? <span className="text-destructive"><TriangleAlert aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />Line {sayCount(mistake.line)}: {mistake.why}</span> : !saying?.failed && saying?.text}
      </span>
      {mistake && <Button ref={goRef} type="button" variant="link" className="px-0" onClick={() => onGo(mistake.line)}>Go to it</Button>}
      {saying?.failed && <span role="alert" className="text-destructive">{saying.text}</span>}
      <span className="flex-1" />
      {keys && <span className="max-md:hidden">{keys}</span>}
      <span>{about}</span>
    </div>
  );
}
