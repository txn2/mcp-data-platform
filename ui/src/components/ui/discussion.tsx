import * as React from "react";
import { Bot, Boxes, SquareCheck, Zap } from "lucide-react";

import { placesOf, type Actor } from "@/lib/discussion";
import { activeMentionQuery, replaceMentionQuery, replaceQuery, splitBody, type Mark, type MentionQuery } from "@/lib/mentions";
import { cn } from "@/lib/utils";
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
function useGrow(area: React.RefObject<HTMLTextAreaElement | null>, value: string, highest: number) {
  React.useLayoutEffect(() => {
    const el = area.current;
    if (!el) return;
    // Back to the height of its rows first, so that it shrinks as well.
    el.style.height = "auto";
    const edges = el.offsetHeight - el.clientHeight;
    const wanted = el.scrollHeight + edges;
    if (wanted <= edges) return; // not laid out
    el.style.height = `${Math.min(wanted, highest)}px`;
    el.style.overflowY = wanted > highest ? "auto" : "hidden";
  }, [area, value, highest]);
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

const isSend = (e: React.KeyboardEvent, alone = false) => e.key === "Enter" && (e.metaKey || e.ctrlKey || (alone && !e.shiftKey && !e.altKey));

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
  /** Enter by itself sends, as in a chat. Shift with Enter makes a new line. */
  enterSends?: boolean;
  /** Escape, when no list of people is open. */
  onEscape?: () => void;
  /** The arrow up, while nothing is written. */
  onUp?: () => void;
  /** The most it grows to before it scrolls. */
  highest?: number;
  areaRef?: React.RefObject<HTMLTextAreaElement | null>;
  hidden?: boolean;
  required?: boolean;
  /** The cursor goes here at once. */
  autoFocus?: boolean;
  onPaste?: (e: React.ClipboardEvent<HTMLTextAreaElement>) => void;
  /** Enter in a list. True where it did something else than a new line. */
  onEnter?: (e: React.KeyboardEvent<HTMLTextAreaElement>) => boolean;
  /** Tab in a list. True where it moved an item: anywhere else Tab leaves the box. */
  onTab?: (e: React.KeyboardEvent<HTMLTextAreaElement>) => boolean;
  className?: string;
}

/** Where a message is written. An @ offers colleagues, who are told, and a # work items. */
export function MessageBox({ value, onChange, label, placeholder, rows = 2, max, naming, onSend, enterSends, onEscape, onUp, highest = MESSAGE_MAX_HEIGHT, areaRef, hidden, required, autoFocus, onPaste, onEnter, onTab, className }: MessageBoxProps) {
  const own = React.useRef<HTMLTextAreaElement>(null);
  const area = areaRef ?? own;
  const id = React.useId();
  const named = useNaming(area, value, onChange, naming);
  const open = named.offers.length > 0;
  useGrow(area, value, highest);

  const keys = open ? namingKeys(named) : { Escape: onEscape, ArrowUp: value === "" ? onUp : undefined };
  const send = () => {
    named.close();
    if (onSend) onSend();
    else area.current?.form?.requestSubmit();
  };
  const press = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    // Safari ends the composing before the key that ended it, which it names 229.
    if (e.nativeEvent.isComposing || e.keyCode === 229) return;
    // Enter chooses while names are offered.
    const sends = isSend(e, enterSends && !open);
    const inList: Partial<Record<string, typeof onEnter>> = open || sends ? {} : { Enter: onEnter, Tab: onTab };
    if (inList[e.key]?.(e)) { e.preventDefault(); return; }
    const act = sends ? send : (keys as Partial<Record<string, () => void>>)[e.key];
    if (!act) return;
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
        autoFocus={autoFocus}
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

/** The start of what a person said, in a row, with the names of colleagues in it standing out. */
export function MessageText({ text, names = {}, find = "" }: { text: string; names?: Record<string, string>; find?: string }) {
  if (find.trim()) {
    const said = splitBody(text).map((s) => (s.kind === "mention" ? `@${names[s.email] ?? s.email}` : s.text)).join("");
    return <Marked text={said} places={placesOf(said, find)} />;
  }
  return <>{splitBody(text).map((s, i) => (s.kind === "mention" ? <b key={i} className="font-medium text-link">@<bdi>{names[s.email] ?? s.email}</bdi></b> : s.text))}</>;
}
