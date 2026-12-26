import * as React from "react";
import { AtSign, Bold, Bot, Boxes, ChevronDown, ChevronRight, Code, Italic, Link, List, Zap, type LucideIcon } from "lucide-react";

import { actorName, applyFormat, placesOf, whyNot, type Actor, type HistoryEntry, type Message, type TextFormat } from "@/lib/discussion";
import { activeMentionQuery, replaceMentionQuery, scanMentions, splitBody, type MentionQuery } from "@/lib/mentions";
import { plural } from "@/lib/values";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { Marked } from "./document-parts";
import { boxClass } from "./field";
import { Result } from "./say";
import { Sheet } from "./sheet";
import { Status } from "./status";
import { KindPicture, PersonPicture, When } from "./values";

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

/** The people to offer for the name being written, and which name that is. */
export interface Naming {
  people: NamedPerson[];
  /** The name being written after an @, or null when there is none. */
  onNaming: (query: string | null) => void;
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
  const people = query && naming ? naming.people : [];

  React.useLayoutEffect(() => {
    if (caret === null) return;
    area.current?.setSelectionRange(caret, caret);
    setCaret(null);
  }, [area, caret]);

  const follow = (text: string, place: number) => {
    const next = naming ? activeMentionQuery(text, place) : null;
    if (next?.query !== query?.query || next?.start !== query?.start) {
      setQuery(next);
      setAt(0);
      naming?.onNaming(next ? next.query.trim() : null);
    }
  };
  const close = () => {
    setQuery(null);
    naming?.onNaming(null);
  };
  const choose = (person: NamedPerson) => {
    if (!query) return;
    const next = replaceMentionQuery(value, query, person.email);
    onChange(next.text);
    setCaret(next.caret);
    close();
    area.current?.focus();
  };
  // The list can get shorter while an arrow key was going down it.
  const chosen = Math.min(at, Math.max(0, people.length - 1));
  const step = (by: 1 | -1) => setAt((chosen + by + people.length) % people.length);
  return { people, at: chosen, setAt, step, follow, close, choose };
}

function namingKeys(named: ReturnType<typeof useNaming>) {
  const choose = () => named.choose(named.people[named.at]!);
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
  className?: string;
}

/** Where a message is written. An @ offers colleagues, who are told. */
export function MessageBox({ value, onChange, label, placeholder, rows = 2, max, naming, onSend, onEscape, areaRef, hidden, required, className }: MessageBoxProps) {
  const own = React.useRef<HTMLTextAreaElement>(null);
  const area = areaRef ?? own;
  const id = React.useId();
  const named = useNaming(area, value, onChange, naming);
  const open = named.people.length > 0;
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
        aria-controls={open ? `${id}-people` : undefined}
        aria-activedescendant={open ? `${id}-${named.at}` : undefined}
        className={cn(boxClass, "h-auto min-h-14 resize-y py-1.5 leading-normal", className)}
        onChange={(e) => { onChange(e.target.value); named.follow(e.target.value, e.target.selectionStart); }}
        onKeyDown={press}
        onKeyUp={follow}
        onClick={follow}
      />
      {open && (
        <div id={`${id}-people`} role="listbox" aria-label="People" className="max-h-48 overflow-y-auto rounded-md border bg-popover shadow-lg">
          {named.people.map((p, i) => (
            <PersonOption key={p.email} id={`${id}-${i}`} person={p} on={i === named.at} onPoint={() => named.setAt(i)} onChoose={() => named.choose(p)} />
          ))}
        </div>
      )}
    </div>
  );
}

function PersonOption({ id, person, on, onPoint, onChoose }: { id: string; person: NamedPerson; on: boolean; onPoint: () => void; onChoose: () => void }) {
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
      <PersonPicture name={person.name} email={person.email} />
      <span className="min-w-0 wrap-anywhere">
        <bdi>{person.name || person.email}</bdi>
        {(person.name || person.note) && <span className="block text-xs text-muted-foreground">{[person.name && person.email, person.note].filter(Boolean).join(", ")}</span>}
      </span>
    </div>
  );
}

const FORMATS: (TextFormat & { label: string; icon: LucideIcon })[] = [
  { label: "Bold", icon: Bold, before: "**", after: "**", placeholder: "bold" },
  { label: "Italic", icon: Italic, before: "_", after: "_", placeholder: "italic" },
  { label: "Code", icon: Code, before: "`", after: "`", placeholder: "code" },
  { label: "Link", icon: Link, before: "[", after: "](https://)", placeholder: "text" },
  { label: "List", icon: List, before: "- ", after: "", placeholder: "item", line: true },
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
      {names && <IconButton label="Mention a person" size="icon-sm" onClick={name}><AtSign aria-hidden /></IconButton>}
    </div>
  );
}

/** What a person said, with the names of colleagues in it standing out. */
export function MessageText({ text, names = {}, find = "" }: { text: string; names?: Record<string, string>; find?: string }) {
  if (find.trim()) {
    const said = splitBody(text).map((s) => (s.kind === "mention" ? `@${names[s.email] ?? s.email}` : s.text)).join("");
    return <Marked text={said} places={placesOf(said, find)} />;
  }
  return <>{splitBody(text).map((s, i) => (s.kind === "mention" ? <b key={i} className="font-medium text-link">@<bdi>{names[s.email] ?? s.email}</bdi></b> : s.text))}</>;
}

export interface Talk {
  /** Posts a new comment, or a reply to the conversation named. Throws when it was not posted. */
  onPost: (text: string, conversation?: string) => Promise<void>;
  onResolve: (conversation: string) => Promise<void>;
  mayResolve: (entry: HistoryEntry) => boolean;
  naming?: Naming;
  /** The names of people named in messages, by address. */
  names?: Record<string, string>;
}

/** The most characters one message can have. */
const MOST = 10_000;

/** People of a conversation come first when one of them is named. */
function nearFirst(naming: Naming | undefined, near: Actor[]): Naming | undefined {
  if (!naming) return undefined;
  const here = new Set(near.map((a) => a.email?.toLowerCase()));
  const rank = (p: NamedPerson) => (here.has(p.email.toLowerCase()) ? 0 : 1);
  return { ...naming, people: [...naming.people].sort((a, b) => rank(a) - rank(b)) };
}

interface WriteMessageProps {
  kind: "new" | "reply";
  draft: string;
  onDraft: (text: string) => void;
  onPost: (text: string) => Promise<void>;
  /** The reply was posted or given up. */
  onClose?: () => void;
  naming?: Naming;
  /** The names of people, by address. */
  names?: Record<string, string>;
  near?: Actor[];
}

type Writing = "" | "busy" | "failed" | "asking";

function useWriting({ kind, draft, onDraft, onPost, onClose, naming, names }: WriteMessageProps) {
  const area = React.useRef<HTMLTextAreaElement>(null);
  const [state, setState] = React.useState<Writing>("");
  const [why, setWhy] = React.useState("");
  const [posted, setPosted] = React.useState("");
  React.useEffect(() => {
    const el = area.current;
    if (kind !== "reply" || !el) return;
    el.focus();
    el.setSelectionRange(el.value.length, el.value.length);
  }, [kind]);

  const leave = () => {
    setState("");
    onDraft("");
    // The button that had the cursor goes away.
    area.current?.focus();
    onClose?.();
  };
  const post = () => {
    if (!draft.trim() || state === "busy") return;
    setState("busy");
    onPost(draft.trim()).then(() => { setPosted(told(draft, naming, names)); leave(); }, (e: unknown) => { setWhy(whyNot(e)); setState("failed"); });
  };
  const giveUp = () => (draft.trim() ? setState("asking") : onClose?.());
  const write = (text: string) => {
    onDraft(text);
    setPosted("");
    if (state === "failed") setState("");
  };
  return { area, state, why, posted, post, giveUp, write, leave, keep: () => setState("") };
}

/** A message being written, with what sends it. Nothing typed is lost without asking. */
export function WriteMessage(props: WriteMessageProps) {
  const { kind, draft, naming, near = [] } = props;
  const { area, state, why, posted, post, giveUp, write, leave, keep } = useWriting(props);
  const label = kind === "new" ? "Write a comment" : "Reply";
  const busy = state === "busy";
  const started = kind === "reply" || draft !== "";
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <MessageBox areaRef={area} label={label} placeholder={label} value={draft} max={MOST} naming={nearFirst(naming, near)} onSend={post} onEscape={started ? giveUp : undefined} onChange={write} />
      <Result>{posted}</Result>
      {state === "failed" && <p role="alert" className="text-destructive">Your comment could not be posted: {why} Your text is kept.</p>}
      {started && (
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" busy={busy && "Posting…"} disabled={!draft.trim()} onClick={post}>{postWords(kind, state === "failed")}</Button>
          <Button type="button" variant="ghost" disabled={busy} onClick={giveUp}>Cancel</Button>
          {naming && <span className="text-xs text-muted-foreground">Type @ to mention and notify someone.</span>}
        </div>
      )}
      <AskToDrop open={state === "asking"} onKeep={keep} onDrop={leave} />
    </div>
  );
}

/** Asks before a message that was not posted is lost. */
function AskToDrop({ open, onKeep, onDrop }: { open: boolean; onKeep: () => void; onDrop: () => void }) {
  return (
    <Sheet
      open={open}
      kind="small"
      title="Discard your comment?"
      dirty={false}
      onClose={onKeep}
      footer={<><Button type="button" variant="outline" onClick={onDrop}>Discard</Button><Button type="button" onClick={onKeep}>Keep editing</Button></>}
    >
      <p>Your text will be lost.</p>
    </Sheet>
  );
}

/** That it was posted, and who gets a message about it. */
function told(text: string, naming: Naming | undefined, names: Record<string, string> = {}): string {
  const who = naming ? [...new Set(scanMentions(text).map((m) => names[m.email] ?? m.email))] : [];
  if (who.length === 0) return "Posted";
  const last = who[who.length - 1]!;
  return who.length > 1 ? `Posted. ${who.slice(0, -1).join(", ")} and ${last} will be notified` : `Posted. ${last} will be notified`;
}

const postWords = (kind: "new" | "reply", again: boolean) => (again ? "Try again" : kind === "new" ? "Post" : "Reply");

function Said({ message, names, find, now }: { message: Message; names?: Record<string, string>; find: string; now: Date }) {
  return (
    <div className="flex gap-2">
      <span className="pt-0.5"><ActorPicture who={message.who} /></span>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-baseline gap-x-1.5"><b><bdi>{actorName(message.who)}</bdi></b><When at={message.at} now={now} className="text-muted-foreground" /></div>
        <p className="mt-0.5 leading-relaxed whitespace-pre-wrap wrap-anywhere"><MessageText text={message.text} names={names} find={find} /></p>
      </div>
    </div>
  );
}

/** The one line a resolved conversation becomes. */
function Settled({ entry, open, hour, onOpen }: { entry: HistoryEntry; open: boolean; hour: React.ReactNode; onOpen: () => void }) {
  const { messages, resolved } = entry.talk!;
  const first = messages[0]?.text ?? "";
  const Arrow = open ? ChevronDown : ChevronRight;
  return (
    <button type="button" data-row aria-expanded={open} onClick={onOpen} className="flex min-h-11 w-full min-w-0 cursor-pointer flex-wrap items-start gap-x-2 rounded-sm py-2 text-left outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring md:min-h-10 md:flex-nowrap">
      <Arrow aria-hidden className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1 wrap-anywhere">
        <Status word="Resolved" why={<>{actorName(resolved!.who)}, {plural(messages.length, "message")}. “{first.slice(0, 60)}{first.length > 60 && "…"}”</>} />
      </span>
      <span className="shrink-0 text-muted-foreground tabular-nums max-md:w-full max-md:pl-5.5">{hour}</span>
    </button>
  );
}

interface ConversationProps {
  entry: HistoryEntry;
  /** Leave it out where people only read. */
  talk?: Talk;
  find: string;
  hour: React.ReactNode;
  now: Date;
  draft: string;
  onDraft: (text: string) => void;
}

/** A conversation among the changes: what was said, a way to answer, and a way to settle it. */
export function Conversation({ entry, talk, find, hour, now, draft, onDraft }: ConversationProps) {
  const { messages, resolved } = entry.talk!;
  const [open, setOpen] = React.useState(false);
  const card = React.useRef<HTMLDivElement>(null);
  const settled = Boolean(resolved);
  const shown = !settled || open;
  // Whoever settles it has the cursor on a button that goes. The one line it
  // becomes takes the cursor when it is there, however late the answer comes.
  const settledHere = React.useRef(false);
  React.useLayoutEffect(() => {
    if (!settled || !settledHere.current) return;
    settledHere.current = false;
    card.current?.querySelector<HTMLElement>("[data-row]")?.focus();
  }, [settled]);
  return (
    <div ref={card} className={cn("grid grid-cols-[minmax(0,1fr)] gap-2.5 rounded-md border", settled ? "px-2 py-0.5" : "px-3 py-2.5")}>
      {settled && <Settled entry={entry} open={open} hour={hour} onOpen={() => setOpen(!open)} />}
      {shown && messages.map((m) => <Said key={m.id} message={m} names={talk?.names} find={find} now={now} />)}
      {shown && talk && <Answer entry={entry} talk={talk} settled={settled} draft={draft} onDraft={onDraft} onSettling={(on) => { settledHere.current = on; }} />}
    </div>
  );
}

/** Answering a conversation and settling it. */
function Answer({ entry, talk, settled, draft, onDraft, onSettling }: { entry: HistoryEntry; talk: Talk; settled: boolean; draft: string; onDraft: (text: string) => void; onSettling: (on: boolean) => void }) {
  const [answering, setAnswering] = React.useState(false);
  const [state, setState] = React.useState<"" | "busy">("");
  const [failed, setFailed] = React.useState("");
  const reply = React.useRef<HTMLButtonElement>(null);
  const was = React.useRef(answering);
  React.useEffect(() => {
    if (was.current && !answering) reply.current?.focus();
    was.current = answering;
  }, [answering]);

  if (answering) {
    return <WriteMessage kind="reply" draft={draft} onDraft={onDraft} naming={talk.naming} names={talk.names} near={entry.talk!.messages.map((m) => m.who)} onPost={(text) => talk.onPost(text, entry.id)} onClose={() => setAnswering(false)} />;
  }
  const settle = () => {
    setState("busy");
    setFailed("");
    onSettling(true);
    talk.onResolve(entry.id).then(
      () => setState(""),
      (e: unknown) => { onSettling(false); setState(""); setFailed(whyNot(e)); },
    );
  };
  return (
    <div className="flex flex-wrap items-center gap-1 pb-1 md:pl-4">
      <Button ref={reply} type="button" variant="ghost" className="text-link" onClick={() => setAnswering(true)}>{settled ? "Reply and reopen" : "Reply"}</Button>
      {!settled && talk.mayResolve(entry) && <Button type="button" variant="ghost" className="text-link" busy={state === "busy" && "Resolving…"} onClick={settle}>Resolve</Button>}
      {draft && <span className="text-xs text-muted-foreground">You started a reply</span>}
      {failed && <p role="alert" className="w-full text-destructive">The discussion could not be resolved: {failed} It is still open.</p>}
    </div>
  );
}

/** Everyone who said something, for whom to offer first. */
export const talkers = (entries: HistoryEntry[]): Actor[] => entries.flatMap((e) => e.talk?.messages.map((m) => m.who) ?? []);
