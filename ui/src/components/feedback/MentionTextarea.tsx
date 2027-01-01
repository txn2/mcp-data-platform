import { useEffect, useRef, useState, type ClipboardEvent, type KeyboardEvent, type ReactNode, type RefObject } from "react";
import { nameOfPath, portalPath } from "@/api/portal/addressName";
import { useMentionCandidates, useMentionEligibility, type MentionCandidate } from "@/api/portal/hooks";
import { useDiscussionPlace, useWorkNamed } from "@/api/portal/hooks/discussion";
import type { FeedbackTarget } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { MESSAGE_MAX_HEIGHT, MessageBox, type NamedPerson, type Naming } from "@/components/ui/discussion";
import { LinkWindow, type NewLink } from "@/components/ui/document-link";
import { MarkdownTools, type ToolId } from "@/components/ui/markdown-tools";
import { addLink, countCharacters, markdownTools, pressEnter, pressTab, wordsToLink, type Writing } from "@/lib/documentMarkdown";
import { showNumber } from "@/lib/quantity";
import { scanMentions } from "@/lib/mentions";
import { FADES, useRow } from "@/components/ui/tabs";
import { useLatest } from "@/lib/useLatest";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { writeAt } from "@/lib/writeAt";
import { useAuthStore } from "@/stores/auth";
import { CommentBody, type WorkRefs } from "./CommentBody";

interface Props {
  target: FeedbackTarget;
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  rows?: number;
  required?: boolean;
  className?: string;
  /** Adds the formatting buttons and Preview above the box. */
  tools?: boolean;
  /** Addresses of the people in the conversation, who are offered first. */
  near?: string[];
  /** The text is not Markdown, so a pasted address stays one. */
  plain?: boolean;
  /** Part of something that has the frame, such as a box with files under it. */
  bare?: boolean;
  /** Escape, when nothing is offered. */
  onEscape?: () => void;
  areaRef?: RefObject<HTMLTextAreaElement | null>;
  /** Ctrl or Command with Enter. Without it, the form around the box is sent. */
  onSend?: () => void;
  /** Wraps the button for a picture in what asks where it comes from. Without it there is none. */
  picture?: (button: ReactNode) => ReactNode;
  "aria-label"?: string;
}

/** The composer grows with its text to this height, then scrolls (#2513). */
export const COMPOSER_MAX_HEIGHT_PX = MESSAGE_MAX_HEIGHT;

/** The most characters a message can have. */
export const LONGEST_MESSAGE = 20_000;
/** From here on, the count is shown. */
const NEARLY = LONGEST_MESSAGE - 1_000;

const candidateName = (c: MentionCandidate) => [c.first_name, c.last_name].filter(Boolean).join(" ");
const toPerson = (c: MentionCandidate): NamedPerson => ({ email: c.email, name: candidateName(c) || undefined, note: c.confirmed ? undefined : "not signed in yet" });

/**
 * DeliveryHint says who the message will reach before it is sent. Someone the
 * item is not shared with by email gets no notification, and a person can only
 * fix that while still writing.
 */
function DeliveryHint({ willNotify, unreachable }: { willNotify: string[]; unreachable: string[] }) {
  return (
    <>
      {willNotify.length > 0 && <p className="text-xs text-muted-foreground wrap-anywhere">Notifying {willNotify.join(", ")}</p>}
      {unreachable.length > 0 && (
        <p className="text-xs text-warn wrap-anywhere">
          {unreachable.join(", ")} {unreachable.length === 1 ? "is" : "are"} not on the list of people this item is shared with and will not be notified. Share the item with them first.
        </p>
      )}
    </>
  );
}

interface Asked {
  text: string;
  mark: string;
}

/** What was typed after a mark, once the typing pauses. */
function usePaused(query: Asked | null): string {
  const [asked, setAsked] = useState("");
  const text = query?.text ?? "";
  useEffect(() => {
    const t = setTimeout(() => setAsked(text), 150);
    return () => clearTimeout(t);
  }, [text]);
  return asked;
}

/** The people who can be named, those in the conversation first. */
function usePeople(target: FeedbackTarget, asked: string, on: boolean, near: string[] = []): NamedPerson[] {
  const { data } = useMentionCandidates(target, asked, on);
  if (!on || !data) return [];
  const here = new Set(near.map((e) => e.toLowerCase()));
  const away = (p: NamedPerson) => Number(!here.has(p.email.toLowerCase()));
  return data.candidates.map(toPerson).sort((a, b) => away(a) - away(b));
}

/** The people, and in a project the work items, that can be named on a target. */
export function useNamed(target: FeedbackTarget, project?: string, near?: string[]): Naming {
  const [query, setQuery] = useState<Asked | null>(null);
  const asked = usePaused(query);
  const people = usePeople(target, asked, query?.mark === "@", near);
  const work = useWorkNamed(project, asked, query?.mark === "#");
  return { people, work: project ? work : undefined, onNaming: (next, mark = "@") => setQuery(next === null ? null : { text: next, mark }) };
}

/** Text in the words of a link: what would end them, or read as formatting, is escaped. */
const linkWords = (text: string) => text.replace(/[\\[\]*_`<]/g, "\\$&");

/**
 * An address of the portal that is pasted becomes a link with the name of what
 * it opens. The address is there at once, and the name when it is known.
 */
function useNamedPaste(value: string, onChange: (value: string) => void) {
  const latest = useLatest({ value, onChange });
  return (e: ClipboardEvent<HTMLTextAreaElement>) => {
    const pasted = e.clipboardData.getData("text/plain").trim();
    const path = portalPath(pasted);
    if (!path) return;
    const { selectionStart: from, selectionEnd: to } = e.currentTarget;
    if (to > from) {
      // Words that were selected are what the link says.
      e.preventDefault();
      onChange(`${value.slice(0, from)}[${linkWords(value.slice(from, to))}](${pasted})${value.slice(to)}`);
      return;
    }
    nameOfPath(path).then((name) => {
      const { value: now, onChange: change } = latest.current;
      const at = now.indexOf(pasted, Math.min(from, now.length));
      // It was taken out again meanwhile, or is a link already.
      if (!name || at < 0 || now[at - 1] === "(") return;
      change(`${now.slice(0, at)}[${linkWords(name)}](${pasted})${now.slice(at + pasted.length)}`);
    }).catch(() => undefined);
  };
}

/** The work items a text about this can name. */
export function useWorkRefs(target: FeedbackTarget): WorkRefs | undefined {
  const place = useDiscussionPlace(target);
  return place?.work_key ? { key: place.work_key, project: place.project_id } : undefined;
}

/** Who a message reaches. Naming yourself notifies nobody, so it is not reported on. */
function useReached(target: FeedbackTarget, value: string) {
  const mine = useAuthStore((s) => s.user?.email ?? "").toLowerCase();
  const named = scanMentions(value).map((m) => m.email).filter((email) => email !== mine);
  const reached = useMentionEligibility(target, named);
  return { willNotify: named.filter((e) => reached[e] === true), unreachable: named.filter((e) => reached[e] === false) };
}

/** Whether the message is seen as it will read. A box that has no way back to writing is written in, and so is one whose message was sent. */
export function usePreview(area: RefObject<HTMLTextAreaElement | null>, value: string, tools = false) {
  const [on, setOn] = useState(false);
  const written = useRef(false);
  useEffect(() => {
    if (written.current && value === "") setOn(false);
    written.current = value !== "";
  }, [value]);
  useEffect(() => {
    if (!tools) setOn(false);
  }, [tools]);
  const set = (next: boolean) => {
    setOn(next);
    if (!next) requestAnimationFrame(() => area.current?.focus());
  };
  return { previewing: tools && on, set };
}

/**
 * MentionTextarea is where every feedback message is written. An @ offers the
 * people who can open the thread's target, so that whoever is offered is also
 * told; in a project a # offers its work items. A name typed by hand that is
 * not among them is posted as text, and the line under the box says so.
 */
export function MentionTextarea({ target, value, onChange, rows = 4, className, tools, bare, plain, near, areaRef, picture, "aria-label": label, ...box }: Props) {
  const own = useRef<HTMLTextAreaElement>(null);
  const area = areaRef ?? own;
  const refs = useWorkRefs(target);
  const naming = useNamed(target, refs?.project, near);
  const reached = useReached(target, value);
  const typing = useTyping(value, onChange, plain);
  const { previewing, set } = usePreview(area, value, tools);
  return (
    <div className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)]", !bare && "gap-1")}>
      {tools && <Tools area={area} value={value} onChange={onChange} previewing={previewing} onPreview={set} picture={picture} />}
      {previewing && <Seen value={value} mentions={reached.willNotify} refs={refs} />}
      <MessageBox
        {...box}
        areaRef={area}
        hidden={previewing}
        label={label ?? "Message"}
        value={value}
        onChange={onChange}
        rows={rows}
        naming={naming}
        {...typing}
        className={cn(bare && "border-0 bg-transparent shadow-none focus-visible:outline-none focus-visible:ring-0", className)}
      />
      <Under bare={bare} value={value} reached={reached} />
    </div>
  );
}

/** What pasting and the keys do in a text that is Markdown. */
export function useTyping(value: string, onChange: (value: string) => void, plain?: boolean) {
  const onPaste = useNamedPaste(value, onChange);
  return plain ? {} : { onPaste, onEnter: (e: AreaKey) => inList(e, onChange, pressEnter), onTab: (e: AreaKey) => inList(e, onChange, (w) => pressTab(w, e.shiftKey)) };
}

/** What is to be known about the message, under the box. */
const Under = ({ bare, value, reached }: { bare?: boolean; value: string; reached: ReturnType<typeof useReached> }) => (
  <div className={cn("grid gap-1 empty:hidden", bare && "px-3 pb-1")}>
    <Length value={value} />
    <DeliveryHint {...reached} />
  </div>
);

/** How long it is, once it is nearly as long as it can be. */
export function Length({ value, what = "A comment" }: { value: string; what?: string }) {
  const length = countCharacters(value);
  if (length <= NEARLY) return null;
  const left = LONGEST_MESSAGE - length;
  if (left < 0) return <p role="alert" className="text-right text-xs font-medium text-destructive tabular-nums">{plural(-left, "character")} too many. {what} has up to {showNumber(LONGEST_MESSAGE)}.</p>;
  return <p className="text-right text-xs text-muted-foreground tabular-nums">{showNumber(left)} characters left</p>;
}

export function Seen({ value, mentions, refs }: { value: string; mentions: string[]; refs?: WorkRefs }) {
  return (
    <div className="min-h-19 px-3 py-2" data-testid="comment-preview">
      {value.trim() ? <CommentBody body={value} mentions={mentions} refs={refs} /> : <p className="text-muted-foreground">Nothing to show yet.</p>}
    </div>
  );
}

const TAB = "aria-pressed:bg-selected aria-pressed:text-link";

interface ToolsProps {
  area: RefObject<HTMLTextAreaElement | null>;
  value: string;
  onChange: (value: string) => void;
  previewing: boolean;
  onPreview: (on: boolean) => void;
  picture?: (button: ReactNode) => ReactNode;
  only?: readonly ToolId[];
  className?: string;
}

/** Changes the text of a box and puts the cursor where the change leaves it. */
function useTextEdit({ area, value, onChange }: Pick<ToolsProps, "area" | "value" | "onChange">) {
  const now = (): Writing => ({ text: value, from: area.current?.selectionStart ?? value.length, to: area.current?.selectionEnd ?? value.length });
  const edit = (change: (w: Writing) => Writing | null): boolean => {
    const next = change(now());
    if (!next) return false;
    writeAt(area.current, () => onChange(next.text), next.from, next.to);
    area.current?.focus();
    // The box looks for a name where the cursor now is.
    area.current?.click();
    return true;
  };
  return { now, edit };
}

const nameSomeone = ({ text, from, to }: Writing): Writing => {
  const put = from > 0 && !/\s/.test(text[from - 1]!) ? " @" : "@";
  return { text: text.slice(0, from) + put + text.slice(to), from: from + put.length, to: from + put.length };
};

/** Writing or seeing the message as it will read, and the formatting. */
export function Tools(props: ToolsProps) {
  const { previewing, onPreview, picture, only, className } = props;
  const { now, edit } = useTextEdit(props);
  const [linking, setLinking] = useState<string | null>(null);
  const link = (made: NewLink) => {
    setLinking(null);
    // The window gives the cursor back to what opened it first.
    setTimeout(() => edit((w) => addLink(w, made)));
  };
  const row = useRef<HTMLDivElement>(null);
  useRow(row);
  return (
    <div ref={row} className={cn("flex items-center gap-1 border-b px-1.5 py-1 max-md:overflow-x-auto max-md:[scrollbar-width:none] max-md:*:shrink-0 md:flex-wrap", FADES, className)}>
      <Button type="button" size="xs" variant="ghost" className={TAB} aria-pressed={!previewing} onClick={() => onPreview(false)}>Write</Button>
      <Button type="button" size="xs" variant="ghost" className={TAB} aria-pressed={previewing} onClick={() => onPreview(true)}>Preview</Button>
      {!previewing && <MarkdownTools small only={only} onTool={(tool) => edit(markdownTools[tool])} onLink={() => setLinking(wordsToLink(now()))} picture={picture} onPerson={() => edit(nameSomeone)} />}
      {linking !== null && <LinkWindow words={linking} onAdd={link} onClose={() => setLinking(null)} />}
    </div>
  );
}

type AreaKey = KeyboardEvent<HTMLTextAreaElement>;

/** What a key does in a list. Where it does nothing there, it does what it does anywhere. */
function inList(e: AreaKey, onChange: (text: string) => void, press: (w: Writing) => Writing | null): boolean {
  const { value: text, selectionStart: from, selectionEnd: to } = e.currentTarget;
  const next = e.shiftKey && e.key === "Enter" ? null : press({ text, from, to });
  if (!next) return false;
  writeAt(e.currentTarget, () => onChange(next.text), next.from, next.to);
  return true;
}
