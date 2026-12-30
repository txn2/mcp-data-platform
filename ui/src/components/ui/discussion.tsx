import * as React from "react";
import { AtSign, Bold, Bot, Boxes, Code, Italic, Link, List, Quote, SquareCheck, Zap, type LucideIcon } from "lucide-react";

import { applyFormat, placesOf, type Actor, type TextFormat } from "@/lib/discussion";
import { activeMentionQuery, replaceMentionQuery, replaceQuery, splitBody, type Mark, type MentionQuery } from "@/lib/mentions";
import { cn } from "@/lib/utils";
import { IconButton } from "./button";
import { Marked } from "./document-parts";
import { boxClass } from "./field";
import { KindPicture, PersonPicture } from "./values";

/** The picture of whoever did or said something. */
export function ActorPicture({ who }: { who: Actor }) {
  if (who.kind === "assistant") return <KindPicture icon={Bot} />;
  if (who.kind === "automation") return <KindPicture icon={Zap} />;
  if (who.kind === "portal") return <KindPicture icon={Boxes} />;
  return <PersonPicture name={who.name} email={who.email || who.name || "?"} />;
}

/** Someone who can be named in a message. */
export interface NamedPerson {
  email: string;
  name?: string;
  /** What to know before naming them: "not signed in yet". */
  note?: string;
}

/** A work item that can be named in a message. */
export interface NamedWork {
  /** Its number, which is what is written: "OPS-27". */
  reference: string;
  title: string;
}

/** The people and work items to offer for the name being written, and which name that is. */
export interface Naming {
  people: NamedPerson[];
  /** Left out where no work item can be named. */
  work?: NamedWork[];
  /** The name being written after an @ or a #, or null when there is none. */
  onNaming: (query: string | null, mark?: Mark) => void;
}

/** One thing that is offered, and what is written when it is chosen. */
type Offer = { id: string; person: NamedPerson; work?: undefined } | { id: string; work: NamedWork; person?: undefined };

function offersFor(query: MentionQuery | null, naming?: Naming): Offer[] {
  if (!query || !naming) return [];
  if (query.mark === "#") return (naming.work ?? []).map((work) => ({ id: work.reference, work }));
  return naming.people.map((person) => ({ id: person.email, person }));
}

/** The most a message box grows to before it scrolls. */
export const MESSAGE_MAX_HEIGHT = 320;

/** As high as its text, from the height its rows give it up to a most. */
function useGrow(area: React.RefObject<HTMLTextAreaElement | null>, value: string) {
  React.useLayoutEffect(() => {
    const el = area.current;
    if (!el) return;
    // Back to the height of its rows first, so that it shrinks as well.
    el.style.height = "auto";
    const edges = el.offsetHeight - el.clientHeight;
    const wanted = el.scrollHeight + edges;
    if (wanted <= edges) return; // not laid out
    el.style.height = `${Math.min(wanted, MESSAGE_MAX_HEIGHT)}px`;
    el.style.overflowY = wanted > MESSAGE_MAX_HEIGHT ? "auto" : "hidden";
  }, [area, value]);
}

/** The name being written, who is offered for it, and choosing one of them. */
function useNaming(area: React.RefObject<HTMLTextAreaElement | null>, value: string, onChange: (text: string) => void, naming?: Naming) {
  const [query, setQuery] = React.useState<MentionQuery | null>(null);
  const [at, setAt] = React.useState(0);
  const [caret, setCaret] = React.useState<number | null>(null);
  const offers = offersFor(query, naming);

  React.useLayoutEffect(() => {
    if (caret === null) return;
    area.current?.setSelectionRange(caret, caret);
    setCaret(null);
  }, [area, caret]);

  const follow = (text: string, place: number) => {
    if (!naming) return;
    const next = activeMentionQuery(text, place, naming.work ? ["@", "#"] : ["@"]);
    if (next?.query === query?.query && next?.start === query?.start) return;
    setQuery(next);
    setAt(0);
    if (next) naming.onNaming(next.query.trim(), next.mark);
    else naming.onNaming(null);
  };
  const close = () => {
    setQuery(null);
    naming?.onNaming(null);
  };
  const choose = ({ person, work }: Offer) => {
    if (!query) return;
    const next = person ? replaceMentionQuery(value, query, person.email) : replaceQuery(value, query, work.reference);
    onChange(next.text);
    setCaret(next.caret);
    close();
    area.current?.focus();
  };
  // The list can get shorter while an arrow key was going down it.
  const chosen = Math.min(at, Math.max(0, offers.length - 1));
  const step = (by: 1 | -1) => setAt((chosen + by + offers.length) % offers.length);
  return { offers, at: chosen, setAt, step, follow, close, choose };
}

function namingKeys(named: ReturnType<typeof useNaming>) {
  const choose = () => named.choose(named.offers[named.at]!);
  return { ArrowDown: () => named.step(1), ArrowUp: () => named.step(-1), Enter: choose, Tab: choose, Escape: named.close };
}

const isSend = (e: React.KeyboardEvent) => e.key === "Enter" && (e.metaKey || e.ctrlKey);

export interface MessageBoxProps {
  value: string;
  onChange: (text: string) => void;
  /** What the box is for, for a screen reader: "Reply". */
  label: string;
  placeholder?: string;
  rows?: number;
  max?: number;
  naming?: Naming;
  /** Ctrl or Command with Enter. Leave it out to send the form around it. */
  onSend?: () => void;
  /** Escape, when no list of people is open. */
  onEscape?: () => void;
  areaRef?: React.RefObject<HTMLTextAreaElement | null>;
  hidden?: boolean;
  required?: boolean;
  onPaste?: (e: React.ClipboardEvent<HTMLTextAreaElement>) => void;
  className?: string;
}

/** Where a message is written. An @ offers colleagues, who are told, and a # work items. */
export function MessageBox({ value, onChange, label, placeholder, rows = 2, max, naming, onSend, onEscape, areaRef, hidden, required, onPaste, className }: MessageBoxProps) {
  const own = React.useRef<HTMLTextAreaElement>(null);
  const area = areaRef ?? own;
  const id = React.useId();
  const named = useNaming(area, value, onChange, naming);
  const open = named.offers.length > 0;
  useGrow(area, value);

  const keys = open ? namingKeys(named) : onEscape ? { Escape: onEscape } : {};
  const send = () => {
    named.close();
    if (onSend) onSend();
    else area.current?.form?.requestSubmit();
  };
  const press = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    const act = isSend(e) ? send : (keys as Partial<Record<string, () => void>>)[e.key];
    if (!act || e.nativeEvent.isComposing) return;
    e.preventDefault();
    // A window around the box stays open.
    e.stopPropagation();
    act();
  };
  const follow = (e: React.SyntheticEvent<HTMLTextAreaElement>) => named.follow(e.currentTarget.value, e.currentTarget.selectionStart);

  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)]" onBlur={(e) => { if (!e.currentTarget.contains(e.relatedTarget)) named.close(); }}>
      <textarea
        ref={area}
        hidden={hidden}
        aria-label={label}
        placeholder={placeholder}
        rows={rows}
        maxLength={max}
        required={required}
        value={value}
        aria-autocomplete={naming ? "list" : undefined}
        aria-controls={open ? `${id}-offers` : undefined}
        aria-activedescendant={open ? `${id}-${named.at}` : undefined}
        className={cn(boxClass, "h-auto min-h-14 resize-y py-1.5 leading-normal", className)}
        onChange={(e) => { onChange(e.target.value); named.follow(e.target.value, e.target.selectionStart); }}
        onPaste={onPaste}
        onKeyDown={press}
        onKeyUp={follow}
        onClick={follow}
      />
      {open && (
        <div id={`${id}-offers`} role="listbox" aria-label="Suggestions" className="max-h-48 overflow-y-auto rounded-md border bg-popover shadow-lg">
          {named.offers.map((o, i) => (
            <Option key={o.id} id={`${id}-${i}`} offer={o} on={i === named.at} onPoint={() => named.setAt(i)} onChoose={() => named.choose(o)} />
          ))}
        </div>
      )}
    </div>
  );
}

function Option({ id, offer, on, onPoint, onChoose }: { id: string; offer: Offer; on: boolean; onPoint: () => void; onChoose: () => void }) {
  const row = React.useRef<HTMLDivElement>(null);
  React.useEffect(() => {
    if (on) row.current?.scrollIntoView?.({ block: "nearest" });
  }, [on]);
  return (
    <div
      ref={row}
      id={id}
      role="option"
      aria-selected={on}
      className={cn("flex min-h-11 cursor-pointer items-center gap-2 px-2.5 py-1.5 md:min-h-9.5", on && "bg-accent")}
      // The cursor stays in the message.
      onMouseDown={(e) => e.preventDefault()}
      onMouseMove={onPoint}
      onClick={onChoose}
    >
      {offer.person ? <PersonWords person={offer.person} /> : <WorkWords work={offer.work} />}
    </div>
  );
}

const PersonWords = ({ person }: { person: NamedPerson }) => (
  <>
    <PersonPicture name={person.name} email={person.email} />
    <span className="min-w-0 wrap-anywhere">
      <bdi>{person.name || person.email}</bdi>
      {(person.name || person.note) && <span className="block text-xs text-muted-foreground">{[person.name && person.email, person.note].filter(Boolean).join(", ")}</span>}
    </span>
  </>
);

const WorkWords = ({ work }: { work: NamedWork }) => (
  <>
    <SquareCheck aria-hidden className="size-4 shrink-0 text-muted-foreground" />
    <span className="min-w-0 wrap-anywhere"><span className="text-muted-foreground">{work.reference}</span> {work.title}</span>
  </>
);

const FORMATS: (TextFormat & { label: string; icon: LucideIcon })[] = [
  { label: "Bold", icon: Bold, before: "**", after: "**", placeholder: "bold" },
  { label: "Italic", icon: Italic, before: "_", after: "_", placeholder: "italic" },
  { label: "Link", icon: Link, before: "[", after: "](https://)", placeholder: "text" },
  { label: "Code", icon: Code, before: "`", after: "`", placeholder: "code" },
  { label: "List", icon: List, before: "- ", after: "", placeholder: "item", line: true },
  { label: "Quote", icon: Quote, before: "> ", after: "", placeholder: "text", line: true },
];

/** Formatting for the message box beside it, written as Markdown. */
export function FormatBar({ area, value, onChange, names = false }: { area: React.RefObject<HTMLTextAreaElement | null>; value: string; onChange: (text: string) => void; /** Whether colleagues can be named. */ names?: boolean }) {
  const put = (f: TextFormat) => {
    const el = area.current;
    const next = applyFormat(value, el?.selectionStart ?? value.length, el?.selectionEnd ?? value.length, f);
    onChange(next.text);
    requestAnimationFrame(() => {
      el?.focus();
      el?.setSelectionRange(next.start, next.end);
      // The box looks for a name where the cursor now is.
      el?.click();
    });
  };
  const name = () => {
    const from = area.current?.selectionStart ?? value.length;
    put({ before: from > 0 && !/\s/.test(value[from - 1]!) ? " @" : "@", after: "", placeholder: "" });
  };
  return (
    <div role="toolbar" aria-label="Formatting" className="flex flex-wrap items-center">
      {FORMATS.map((f) => <IconButton key={f.label} label={f.label} size="icon-sm" onClick={() => put(f)}><f.icon aria-hidden /></IconButton>)}
      {names && <IconButton label="Name someone" size="icon-sm" onClick={name}><AtSign aria-hidden /></IconButton>}
    </div>
  );
}

/** The start of what a person said, in a row, with the names of colleagues in it standing out. */
export function MessageText({ text, names = {}, find = "" }: { text: string; names?: Record<string, string>; find?: string }) {
  if (find.trim()) {
    const said = splitBody(text).map((s) => (s.kind === "mention" ? `@${names[s.email] ?? s.email}` : s.text)).join("");
    return <Marked text={said} places={placesOf(said, find)} />;
  }
  return <>{splitBody(text).map((s, i) => (s.kind === "mention" ? <b key={i} className="font-medium text-link">@<bdi>{names[s.email] ?? s.email}</bdi></b> : s.text))}</>;
}
