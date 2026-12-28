import { useEffect, useRef, useState, type ReactNode } from "react";
import { SearchX } from "lucide-react";

import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import type { Crumb } from "@/components/patterns/PageHeader";
import { DetailPage } from "@/components/ui/detail";
import { Card } from "@/components/ui/card";
import { ToastPlace } from "@/components/ui/sheet";
import { Say } from "@/components/ui/say";
import { Button } from "@/components/ui/button";
import { useElementWidth } from "@/hooks/useElementWidth";
import type { Navigate } from "./KnowledgeFrame";

/** What is drawn, or how it is drawn where only one column fits. */
type ByWidth = ReactNode | ((narrow: boolean) => ReactNode);

/** Where a page belongs: its list, and the section that has the list. */
export interface Up extends Crumb {
  home: Crumb;
}

export const upTo = (onNavigate: Navigate, label: string, path: string): Up => ({ label, onOpen: () => onNavigate(path), home: { label: "Knowledge", onOpen: () => onNavigate("/knowledge") } });

/** What is read about one insight, change or memory, by itself on its page. */
export interface ThingPageProps {
  /** The list it belongs to, and the way back to it. */
  up: Crumb | Up;
  /** What it is, inside a sentence: "insight". */
  word: string;
  name: string;
  /** Who and when, under the name. */
  line?: ReactNode;
  /** A small button beside the name, such as the star. */
  marks?: ReactNode;
  actions?: ReactNode;
  load?: "loading" | "failed" | "gone";
  onAgain: () => void;
  /** Why it may not be there, and what the button back says. */
  gone: { text: string; go: string };
  /** What it says. It comes first on every width. */
  first?: ByWidth;
  /** How it stands and what can be done: beside it, or right after it on a phone. */
  top?: ByWidth;
  /** The rest of it. */
  main?: ReactNode;
  /** Facts about it: beside, or last on a phone. */
  side?: ReactNode;
  /** Stays at the foot of a narrow screen. */
  bar?: ReactNode;
  /** What the two columns are called where only one of them fits: "Text", "About". */
  split?: [first: string, side: string];
}

/** How the read of one thing stands: not there, and not for this reader, are the same answer. */
export const loadOf = (there: boolean, error: unknown) => {
  if (there) return undefined;
  if (!error) return "loading" as const;
  return (error as { status?: number }).status === 404 ? ("gone" as const) : ("failed" as const);
};

const BESIDE = 820;
const COLUMN = "grid grid-cols-[minmax(0,1fr)] content-start gap-3";

const capital = (word: string) => word.charAt(0).toUpperCase() + word.slice(1);

/** The name of what is shown takes the cursor when another one is shown in its place. */
function useNamed(name: string) {
  const box = useRef<HTMLDivElement>(null);
  const was = useRef(name);
  useEffect(() => {
    // It has no name while it is read.
    if (!name || was.current === name) return;
    const another = was.current !== "";
    was.current = name;
    if (another) box.current?.querySelector("h1")?.focus();
  }, [name]);
  return box;
}

/** One column under the other, or one of them at a time. */
function Narrow({ split, first, top, main, side }: Pick<ThingPageProps, "split" | "main" | "side"> & { first: ReactNode; top: ReactNode }) {
  const [at, setAt] = useState<"first" | "side">("first");
  if (!split) return <div className={COLUMN}>{first}{top}{main}{side}</div>;
  return (
    <div className={COLUMN}>
      <SegmentedControl label="Show" value={at} onChange={setAt} options={[{ value: "first", label: split[0], text: split[0] }, { value: "side", label: split[1], text: split[1] }]} />
      {at === "first" ? <>{first}{main}</> : <>{top}{side}</>}
    </div>
  );
}

export function ThingPage({ up, word, name, marks, line, actions, load, onAgain, gone, first, top, main, side, bar, split }: ThingPageProps) {
  const box = useNamed(name);
  const wide = useElementWidth(box, 1000) >= BESIDE;
  const crumbs = "home" in up ? [up.home, up] : [up];
  const drawn = (part: ByWidth) => (typeof part === "function" ? part(!wide) : part);
  const standing = drawn(top);
  const text = drawn(first);
  const beside = Boolean(standing || side);
  if (load === "gone") {
    return (
      <DetailPage crumbs={crumbs} word={word} name={capital(word)}>
        <Card className="px-5 py-0"><Say icon={SearchX} title={`This ${word} was not found`} actions={<Button type="button" onClick={up.onOpen}>{gone.go}</Button>}>{gone.text}</Say></Card>
      </DetailPage>
    );
  }
  return (
    <div ref={box}>
      <DetailPage crumbs={crumbs} word={word} name={load ? capital(word) : name} load={load} onAgain={onAgain} marks={marks} actions={actions} about={line && <div className="flex flex-wrap items-baseline gap-x-3 text-muted-foreground">{line}</div>}>
        {wide && beside
          ? <div className="grid grid-cols-[minmax(0,1fr)_18.5rem] items-start gap-3"><div className={COLUMN}>{text}{main}</div><div className={COLUMN}>{standing}{side}</div></div>
          : <Narrow split={split} first={text} top={standing} main={main} side={side} />}
      </DetailPage>
      {!wide && bar && <div className="sticky -bottom-3 z-10 sm:-bottom-6 -mx-3 mt-3 border-t bg-card px-3 py-2.5 shadow-lg"><ToastPlace className="has-data-[slot=toast]:mb-2.5" /><div className="flex flex-wrap items-center gap-2">{bar}</div></div>}
    </div>
  );
}

/** One box on such a page, with its own heading. */
export function Part({ title, children, id, quiet }: { title: ReactNode; children: ReactNode; id?: string; /** The heading is only read out. */ quiet?: boolean }) {
  return (
    <Card id={id} className="grid grid-cols-[minmax(0,1fr)] gap-2 px-3.5 py-3">
      <h2 className={quiet ? "sr-only" : "font-semibold"}>{title}</h2>
      {children}
    </Card>
  );
}
