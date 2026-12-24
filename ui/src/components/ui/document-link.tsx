import * as React from "react";
import { BookOpen, FileText, Globe, LayoutGrid, MessageSquareText, type LucideIcon } from "lucide-react";

import { placesIn } from "@/lib/documentFind";
import { isAddress, wholeAddress } from "@/lib/documentMarkdown";
import { refOf } from "@/lib/refScheme";
import { useLinkSearch, type LinkTarget } from "@/lib/useLinkSearch";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { Marked } from "./document-parts";
import { Field, boxClass } from "./field";
import { Sheet } from "./sheet";
import { KindPicture } from "./values";

const KINDS: Record<LinkTarget["kind"], { icon: LucideIcon; label: string }> = {
  asset: { icon: LayoutGrid, label: "Asset" },
  knowledge_page: { icon: BookOpen, label: "Knowledge page" },
  prompt: { icon: MessageSquareText, label: "Prompt" },
  resource: { icon: FileText, label: "Resource" },
};

export interface NewLink {
  words: string;
  address: string;
  /** What it opens, unless that is a web page. */
  target?: LinkTarget;
}

interface LinkWindowProps {
  /** The words that were selected. */
  words: string;
  /** What this person used last, offered before anything is typed. */
  recent?: LinkTarget[];
  onAdd: (link: NewLink) => void;
  onClose: () => void;
}

/** Adds a link to a text: to something in the portal, or to a web page. */
export function LinkWindow({ words: selected, recent = [], onAdd, onClose }: LinkWindowProps) {
  const [typed, setTyped] = React.useState("");
  const [words, setWords] = React.useState(selected);
  const [target, setTarget] = React.useState<LinkTarget | null>(null);
  const wordsRef = React.useRef<HTMLInputElement>(null);
  const searchRef = React.useRef<HTMLInputElement>(null);
  const id = React.useId();
  const address = isAddress(typed) ? wholeAddress(typed) : "";
  const name = target?.name ?? address;

  const choose = (next: LinkTarget | null) => {
    setTarget(next);
    // The box the cursor was in is about to go away.
    setTimeout(() => (next ? wordsRef : searchRef).current?.focus());
  };
  const add = () => {
    if (!name) return;
    onAdd({ words: words.trim() || name, address: target ? refOf(target.kind, target.id) : address, target: target ?? undefined });
  };

  return (
    <Sheet
      open
      onClose={onClose}
      title="Add a link"
      dirty={false}
      onSubmit={add}
      footer={
        <>
          <Button type="button" variant="outline" className="max-md:flex-1" onClick={onClose}>Cancel</Button>
          <Button type="submit" className="max-md:flex-1" disabled={!name}>Add link</Button>
        </>
      }
    >
      <div className="grid gap-4">
        <Field id={`${id}-open`} label="What should it open?" required message="">
          {target
            ? <Chosen target={target} onChange={() => choose(null)} />
            : <Finding id={`${id}-open`} typed={typed} setTyped={setTyped} address={address} recent={recent} searchRef={searchRef} onChoose={choose} />}
        </Field>
        <Field id={`${id}-words`} label="Words to show" message="" note="Leave empty to use its name.">
          <input ref={wordsRef} id={`${id}-words`} aria-describedby={`${id}-words-note`} className={boxClass} value={words} maxLength={300} placeholder={name || "The name of what it opens"} onChange={(e) => setWords(e.target.value)} />
        </Field>
        {target && <p className="text-muted-foreground">People who cannot open this item see its name, but not what is in it.</p>}
      </div>
    </Sheet>
  );
}

function Chosen({ target, onChange }: { target: LinkTarget; onChange: () => void }) {
  return (
    <div className="flex items-center gap-2.5 rounded-md border px-2.5 py-2">
      <KindPicture icon={KINDS[target.kind].icon} size="large" />
      <div className="min-w-0 flex-1">
        <div className="wrap-anywhere">{target.name}</div>
        <div className="text-muted-foreground">{KINDS[target.kind].label}</div>
      </div>
      <Button type="button" variant="ghost" onClick={onChange}>Change</Button>
    </div>
  );
}

interface FindingProps {
  id: string;
  typed: string;
  setTyped: (typed: string) => void;
  address: string;
  recent: LinkTarget[];
  searchRef: React.RefObject<HTMLInputElement | null>;
  onChoose: (target: LinkTarget) => void;
}

function Finding({ id, typed, setTyped, address, recent, searchRef, onChoose }: FindingProps) {
  const list = React.useRef<HTMLDivElement>(null);
  const search = useLinkSearch(address ? "" : typed);
  const offered = typed.trim() ? search.found : recent.slice(0, 5);

  const enter = (e: React.KeyboardEvent) => {
    if (e.key !== "Enter" || address) return;
    e.preventDefault();
    if (!search.looking && offered[0]) onChoose(offered[0]);
  };

  return (
    <div className="grid gap-2" onKeyDown={(e) => moveInList(e, searchRef, list)}>
      <input ref={searchRef} id={id} type="search" autoComplete="off" onKeyDown={enter} className={cn(boxClass, "[&::-webkit-search-cancel-button]:hidden")} placeholder="Search the portal, or paste an address" value={typed} onChange={(e) => setTyped(e.target.value)} />
      {address
        ? <p className="text-muted-foreground wrap-anywhere"><Globe aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />Opens the web page {address.slice(0, 90)}</p>
        : (
          <>
            {offered.length > 0 && (
              <div ref={list} className="grid max-h-75 overflow-y-auto rounded-md border py-1">
                {!typed.trim() && <div className="px-3 pt-1 text-xs text-muted-foreground">Used recently</div>}
                {offered.map((target) => <Offer key={`${target.kind}:${target.id}`} target={target} typed={typed} onChoose={onChoose} />)}
              </div>
            )}
            {typed.trim() && <Outcome typed={typed} search={search} />}
          </>
        )}
    </div>
  );
}

/** Down goes from the search into what it found, and up comes back to it. */
function moveInList(e: React.KeyboardEvent, search: React.RefObject<HTMLInputElement | null>, list: React.RefObject<HTMLDivElement | null>) {
  const by = { ArrowDown: 1, ArrowUp: -1 }[e.key];
  const items = [...(list.current?.querySelectorAll("button") ?? [])];
  if (!by || items.length === 0) return;
  e.preventDefault();
  const at = items.findIndex((item) => item === document.activeElement) + by;
  if (at < 0) search.current?.focus();
  else items[Math.min(at, items.length - 1)]?.focus();
}

function Offer({ target, typed, onChoose }: { target: LinkTarget; typed: string; onChoose: (target: LinkTarget) => void }) {
  const { icon: Icon, label } = KINDS[target.kind];
  return (
    <button type="button" className="flex min-h-11 w-full min-w-0 items-center gap-2.5 px-3 py-1.5 text-left outline-none hover:bg-accent focus-visible:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring" onClick={() => onChoose(target)}>
      <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 wrap-anywhere">
        <Marked text={target.name} places={placesIn(target.name, typed.trim())} />
        <span className="block text-muted-foreground">{label}</span>
      </span>
    </button>
  );
}

function Outcome({ typed, search }: { typed: string; search: ReturnType<typeof useLinkSearch> }) {
  let said = "";
  if (search.looking) said = "Looking…";
  else if (search.failed) said = "Part of the portal could not be searched, so something may be missing. You can still paste an address.";
  else if (search.found.length === 0) said = `Nothing in the portal matches “${typed.trim()}”. To link to a web page, paste its whole address, starting with https://.`;
  return (
    <>
      <p role="status" className="text-muted-foreground wrap-anywhere empty:hidden">{said}</p>
      {!search.looking && search.failed && <Button type="button" variant="outline" className="w-fit" onClick={search.retry}>Try again</Button>}
    </>
  );
}
