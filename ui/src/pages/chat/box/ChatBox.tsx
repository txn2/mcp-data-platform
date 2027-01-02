import { useEffect, useImperativeHandle, useRef, useState, type ReactNode, type Ref, type RefObject } from "react";
import { Paperclip } from "lucide-react";

import type { Chat, ChatPerson } from "@/api/portal/chatTypes";
import { sayWritingIn, useAboutChat } from "@/api/portal/hooks/chats";
import { useMentionEligibility } from "@/api/portal/hooks";
import { useNames } from "@/api/portal/hooks/names";
import { ownNames } from "@/components/discussion/attachments";
import { AskToDrop } from "@/components/discussion/Composer";
import { WaitingFiles } from "@/components/discussion/Files";
import { useGiven } from "@/components/discussion/MessageField";
import { Length, Seen, Tools, useNamed, usePreview, useTyping } from "@/components/feedback/MentionTextarea";
import { Button } from "@/components/ui/button";
import { MessageBox, type Naming } from "@/components/ui/discussion";
import type { ToolId } from "@/components/ui/markdown-tools";
import { FileInput } from "@/components/ui/upload-area";
import { quoteOf, sayNotHere } from "@/lib/chat/words";
import { whyNot } from "@/lib/discussion";
import { scanMentions } from "@/lib/mentions";
import { sayAddress } from "@/lib/person";
import type { Picked } from "@/lib/upload";
import { cn } from "@/lib/utils";
import { useChatPlace } from "../place";
import { useChatWriting, type Written } from "./useChatWriting";

export interface ChatBoxHandle {
  /** Puts what somebody wrote into the box, as a quote. */
  quote: (text: string) => void;
  focus: () => void;
}

export interface ChatBoxProps {
  ref?: Ref<ChatBoxHandle>;
  /** What is not sent is kept under this. */
  draft: string;
  /** What it starts with, where nothing was kept. */
  start?: string;
  label: string;
  placeholder?: string;
  /** The button that sends it. */
  send: string;
  /** A message that is there is changed: its files stay as they are. */
  changing?: boolean;
  /** In a narrow place, so without what formats the text. */
  narrow?: boolean;
  /** The cursor goes here at once. */
  focus?: boolean;
  /** Returns nothing where sending goes on by itself. The text stays until a promise is kept. */
  onSend: (message: Written) => Promise<unknown> | void;
  onCancel?: () => void;
  /** The arrow up, while nothing is written. */
  onUp?: () => void;
}

const TOOLS: readonly ToolId[] = ["bold", "italic", "link", "code", "bullets", "quote", "person"];
const HIGHEST = 160;

/** Who is in a chat that is not a project's. Those of General are read for it. */
function usePeopleIn({ kind, id, people }: Chat): ChatPerson[] | undefined {
  const { data } = useAboutChat(id, kind === "general");
  return kind === "general" ? data?.people : people;
}

/** The people and work items that can be named in a chat. */
function useChatNaming(chat: Chat, project?: string): Naming {
  const ofProject = useNamed({ type: "project", id: chat.id }, project);
  const people = usePeopleIn(chat) ?? [];
  const [typed, setTyped] = useState("");
  if (chat.kind === "project") return ofProject;
  const fits = people.filter((p) => !p.left && `${p.name} ${p.email}`.toLowerCase().includes(typed.toLowerCase()));
  return { people: fits.map(({ email, name }) => ({ email, name: name === email ? undefined : name })), onNaming: (query) => setTyped(query ?? "") };
}

/** Who is named in a text and will not see it. */
function useNotHere(chat: Chat, me: string, text: string): string[] {
  const named = [...new Set(scanMentions(text).map((m) => m.email))].filter((email) => email !== me.toLowerCase());
  const project = chat.kind === "project";
  const reached = useMentionEligibility({ type: "project", id: chat.id }, project ? named : []);
  const people = usePeopleIn(chat);
  const away = named.filter((email) => (project ? reached[email] === false : people && !people.some((p) => p.email.toLowerCase() === email)));
  const names = useNames(away);
  return away.map((email) => names[email] ?? sayAddress(email));
}

/** Sends what is written, and says why it was not. */
function useSending({ onSend, changing }: ChatBoxProps, writing: ReturnType<typeof useChatWriting>, area: RefObject<HTMLTextAreaElement | null>) {
  const [state, setState] = useState<{ busy?: boolean; why?: string }>({});
  const ready = writing.sendable && !state.busy && (!changing || writing.changed);
  const send = () => {
    if (!ready) return;
    const going = onSend(writing.written());
    area.current?.focus();
    if (!going) return writing.sent();
    setState({ busy: true });
    going.then(writing.sent, (e: unknown) => setState({ why: whyNot(e) }));
  };
  return { ...state, ready, send };
}

/** What a page does with the box from outside it. */
function useHandle(ref: Ref<ChatBoxHandle> | undefined, area: RefObject<HTMLTextAreaElement | null>, { setText }: ReturnType<typeof useChatWriting>) {
  useImperativeHandle(ref, () => ({
    focus: () => area.current?.focus(),
    quote: (said) => {
      setText((was) => `${was.trim() ? `${was.trimEnd()}\n\n` : ""}${quoteOf(said)}`);
      requestAnimationFrame(() => {
        const box = area.current;
        box?.focus();
        box?.setSelectionRange(box.value.length, box.value.length);
      });
    },
  }));
}

/** What is written in the box, and everything that changes it. */
function useBox(props: ChatBoxProps) {
  const { ref, draft, start, changing, narrow, onCancel } = props;
  const { chat, refs } = useChatPlace();
  const area = useRef<HTMLTextAreaElement>(null);
  const writing = useChatWriting(chat, draft, start);
  const { text, files } = writing;
  const setText = (next: string) => {
    writing.setText(next);
    if (next.trim() && !changing) sayWritingIn(chat.id);
  };
  const [asking, setAsking] = useState(false);
  const giveUp = () => {
    setAsking(false);
    writing.giveUp();
    onCancel?.();
  };
  const add = (picked: Picked[]) => void files.add(ownNames(picked, files));
  useHandle(ref, area, writing);
  return {
    area, text, files, setText,
    sending: useSending(props, writing, area),
    naming: useChatNaming(chat, refs?.project),
    preview: usePreview(area, text, !narrow),
    typing: useTyping(text, setText),
    add: changing ? undefined : add,
    dropped: useGiven(changing ? undefined : files, add),
    giveUp: onCancel && (() => (writing.changed ? setAsking(true) : giveUp())),
    asking: asking && { onDrop: giveUp, onKeep: () => { setAsking(false); requestAnimationFrame(() => area.current?.focus()); } },
  };
}

/** The cursor starts after what is there already: a browser puts it before. */
function useAtEnd(area: RefObject<HTMLTextAreaElement | null>) {
  useEffect(() => {
    const box = area.current;
    box?.setSelectionRange(box.value.length, box.value.length);
  }, [area]);
}

/** Where a message of a chat is written: one line that grows with its text. */
export function ChatBox(props: ChatBoxProps) {
  const { phone, refs } = useChatPlace();
  const { area, text, files, setText, sending, naming, preview: { previewing, set }, typing, add, dropped: { over, given }, giveUp, asking } = useBox(props);
  useAtEnd(area);
  return (
    <div {...given} data-testid="chat-box" className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] rounded-md border border-input bg-card focus-within:border-ring focus-within:ring-1 focus-within:ring-ring", over && "border-dashed border-primary bg-selected")}>
      {previewing && <Seen value={text} mentions={scanMentions(text).map((m) => m.email)} refs={refs} />}
      <MessageBox
        areaRef={area}
        hidden={previewing}
        label={props.label}
        placeholder={props.placeholder}
        value={text}
        onChange={setText}
        rows={1}
        highest={HIGHEST}
        naming={naming}
        enterSends={!phone}
        onSend={sending.send}
        onEscape={giveUp}
        onUp={props.onUp}
        {...typing}
        autoFocus={props.focus}
        className="min-h-9.5 resize-none border-0 bg-transparent px-3 py-2 shadow-none max-md:min-h-11 max-md:py-2.5 focus-visible:ring-0 focus-visible:outline-none"
      />
      <Notes text={text} why={sending.why} />
      {add && <WaitingFiles files={files} what="message" />}
      <Foot tools={!props.narrow && !phone && <Tools area={area} value={text} onChange={setText} previewing={previewing} onPreview={set} only={TOOLS} className="border-b-0 p-0 @max-[640px]/talk:hidden" />} onFiles={add}>
        {files.busy && <span role="status" className="text-xs text-muted-foreground">Uploading…</span>}
        {giveUp && <Button type="button" variant="outline" onClick={giveUp}>Cancel</Button>}
        <Button type="button" disabled={!sending.ready} busy={sending.busy && "Saving…"} onClick={sending.send}>{props.send}</Button>
      </Foot>
      {asking && <AskToDrop {...asking} />}
    </div>
  );
}

/** What there is to know about the text: how long it is, who will not see it, and why it was not saved. */
function Notes({ text, why }: { text: string; why?: string }) {
  const { chat, me } = useChatPlace();
  const away = useNotHere(chat, me.email, text);
  return (
    <div className="grid gap-1 px-3 pb-1 empty:hidden">
      <Length value={text} what="A message" />
      {away.length > 0 && <p role="status" className="text-xs text-warn wrap-anywhere">{sayNotHere(away)}</p>}
      {why && <p role="alert" className="text-xs text-destructive wrap-anywhere">It was not saved: {why}</p>}
    </div>
  );
}

/** The row under the text: what formats it, files, and sending. */
function Foot({ tools, onFiles, children }: { tools: ReactNode; onFiles?: (picked: Picked[]) => void; children: ReactNode }) {
  const input = useRef<HTMLInputElement>(null);
  return (
    <div className="flex min-w-0 items-center gap-1.5 px-1.5 pb-1.5">
      {tools}
      {onFiles && (
        <>
          <Button type="button" variant="ghost" className={cn(tools && "@min-[640px]/talk:ml-auto")} onClick={() => input.current?.click()}><Paperclip aria-hidden />Attach</Button>
          <FileInput ref={input} label="Files to attach" onFiles={onFiles} />
        </>
      )}
      <span className={cn("flex items-center justify-end gap-2", onFiles && tools ? "@max-[640px]/talk:ml-auto" : "ml-auto")}>{children}</span>
    </div>
  );
}
