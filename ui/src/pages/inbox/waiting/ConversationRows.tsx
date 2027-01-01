import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { BadgeCheck, CircleCheck, ChevronDown } from "lucide-react";

import { answerConversation, askWhetherFixed, MESSAGE_MOST, sayWhetherFixed, setConversationStatus, type WaitingConversation } from "@/api/portal/hooks/conversations";
import { markNotices, noticesChanged } from "@/api/portal/hooks/notifications";
import type { FeedbackTarget, ThreadStatus } from "@/api/portal/types";
import { STATUS_LABEL, STATUS_TONE } from "@/components/feedback/meta";
import { sayTold } from "@/components/feedback/told";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { StatusMark } from "@/components/ui/status";
import { plural } from "@/lib/values";
import { Actions, Quote, Small, Trouble, Why, Words } from "./parts";
import { undoOf, useAnswer, useCursorHome, type RowProps } from "./useAnswer";
import { WriteBox } from "./WriteBox";

/** Who can be named in an answer: whoever can open what it is about. */
function namesIn({ about }: WaitingConversation): FeedbackTarget {
  return about.type === "standalone" || !about.id ? { type: "standalone" } : { type: about.type, id: about.id };
}

const NOUNS = { asset: "asset", collection: "collection", prompt: "prompt", knowledge_page: "knowledge page", project: "topic", standalone: "post" } as const;

/** Answering in the row, and the way into the whole conversation. */
function useAnswering(props: RowProps) {
  const { entry, title, onHold } = props;
  const saving = useAnswer(props);
  const [open, setOpen] = useState(false);
  useCursorHome(title, open);
  const show = (on: boolean) => {
    saving.clear();
    setOpen(on);
    onHold(on);
  };
  const id = entry.conversation?.id ?? "";
  /** Sends the answer, and says it is this row's newest message. */
  const post = async (text: string) => {
    const event = await answerConversation(id, text, saving.after);
    saving.wrote(event.id);
    setOpen(false);
    onHold(false);
  };
  return { ...saving, id, open, show, post };
}

function AnswerBox({ props, answering, onSend }: { props: RowProps; answering: ReturnType<typeof useAnswering>; onSend: (text: string) => void }) {
  const { busy, failure, first, show } = answering;
  return <WriteBox label={`Answer to ${props.first}`} help="Type @ to mention someone." max={MESSAGE_MOST} names={props.entry.conversation && namesIn(props.entry.conversation)} send="Send" sending="Sending…" busy={busy !== ""} failure={failure} first={first} onSend={onSend} onClose={() => show(false)} />;
}

function Whole({ onConversation, id, about, disabled }: Pick<RowProps, "onConversation"> & { id: string; about: string; disabled?: boolean }) {
  return <Button type="button" variant="ghost" aria-label={`Conversation about ${about}`} disabled={disabled} onClick={() => onConversation(id)}>Conversation</Button>;
}

/** The newest answer, so that the reader sees where it stands without opening it. */
function Newest({ conversation, nameOf }: { conversation: WaitingConversation; nameOf: RowProps["nameOf"] }) {
  const { answers, reply } = conversation;
  if (answers === 0) return null;
  return <Small>{plural(answers, "answer")} {reply?.said && <>. Latest from {nameOf(reply.by)}: <Quote text={reply.said} /></>}</Small>;
}

function SignOff({ conversation, nameOf }: { conversation: WaitingConversation; nameOf: RowProps["nameOf"] }) {
  const s = conversation.sign_off;
  if (!s || s.missing.length === 0) return null;
  const rest = s.people - s.approved - s.missing.length;
  return <Small><BadgeCheck aria-hidden className="mr-1 inline size-3.5 align-text-bottom" />Waiting for approval by {s.missing.map(nameOf).join(", ")}{rest > 0 && ` and ${rest} more`}</Small>;
}

const SAID: Record<ThreadStatus, string> = {
  open: "Status changed to Open.",
  acknowledged: "Status changed to Acknowledged.",
  answered: "Status changed to Answered.",
  resolved: "Status changed to Resolved.",
  wont_fix: "Status changed to Won’t fix.",
};

/** Somebody wrote about something of the reader's, and it must be closed. */
export function FeedbackRow(props: RowProps) {
  const { entry, who, first: name, nameOf, onConversation } = props;
  const answering = useAnswering(props);
  const { busy, failure, first, after, run, open, show, id, post } = answering;
  const [answered, setAnswered] = useState(false);
  const c = entry.conversation;
  if (!c) return <Unread {...props} />;
  const status = (to: ThreadStatus) =>
    run(to, async () => {
      const { undo, status_notice } = await setConversationStatus(id, to, after);
      return { text: `${SAID[to]} ${sayTold(status_notice, name)}`, undo: undoOf(undo) };
    });
  const ask = () =>
    run("ask", async () => {
      const { undo } = await askWhetherFixed(id, after);
      return { text: `${name} will be asked in 10 minutes to confirm that it is fixed.`, undo: undoOf(undo) };
    });
  const send = (text: string) => void run("answer", () => post(text).then(() => setAnswered(true)), true);
  return (
    <>
      <Why who={who}>commented on your {NOUNS[c.about.type]}.</Why>
      {c.said && <Words text={c.said} />}
      <Newest conversation={c} nameOf={nameOf} />
      <SignOff conversation={c} nameOf={nameOf} />
      {answered && !open && <p role="status" className="flex items-start gap-1.5"><CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-ok" />Your answer was sent. Mark the feedback as resolved when it is done.</p>}
      {open ? <AnswerBox props={props} answering={answering} onSend={send} /> : (
        <>
          <Trouble failure={failure} first={first} />
          <Actions>
            {answered && <Button type="button" busy={busy === "resolved" && "Saving…"} onClick={() => void status("resolved")}>Mark as resolved</Button>}
            <Button type="button" variant={answered ? "outline" : "default"} disabled={busy !== ""} onClick={() => show(true)}>{answered ? "Reply again" : "Answer"}</Button>
            <Settle status={c.status} name={name} busy={busy !== ""} onStatus={(s) => void status(s)} onAsk={() => void ask()} />
            <Whole id={id} about={entry.title} onConversation={onConversation} />
          </Actions>
        </>
      )}
    </>
  );
}

const SETTLES: { status: ThreadStatus; about: string }[] = [
  { status: "open", about: "Not handled yet" },
  { status: "acknowledged", about: "You will work on it. Removed from this list" },
  { status: "answered", about: "Someone replied. Removed from this list" },
  { status: "resolved", about: "Done. Removed from this list" },
  { status: "wont_fix", about: "No change planned. Removed from this list" },
];

function Settle({ status, name, busy, onStatus, onAsk }: { status: ThreadStatus; name: string; busy: boolean; onStatus: (status: ThreadStatus) => void; onAsk: () => void }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="outline" disabled={busy} aria-label={`Status: ${STATUS_LABEL[status]}. Change it`}>{STATUS_LABEL[status]}<ChevronDown aria-hidden /></Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-80 max-w-[calc(100vw-2rem)]">
        {SETTLES.map((s) => (
          <DropdownMenuItem key={s.status} className="items-start" onSelect={() => s.status !== status && onStatus(s.status)}>
            <StatusMark tone={STATUS_TONE[s.status]} className="mt-1" />
            <span className="grid flex-1"><span className="font-medium">{STATUS_LABEL[s.status]}</span><span className="text-xs text-muted-foreground">{s.about}</span></span>
          </DropdownMenuItem>
        ))}
        <DropdownMenuSeparator />
        <DropdownMenuItem className="items-start" onSelect={onAsk}>
          <CircleCheck aria-hidden className="mt-0.5" />
          <span className="grid flex-1"><span className="font-medium">Ask {name} to confirm the fix</span><span className="text-xs text-muted-foreground">Removed from this list until they answer</span></span>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** Somebody named the reader. An answer settles it, and so does saying that none is needed. */
export function MentionRow(props: RowProps) {
  const { entry, who, nameOf, onConversation } = props;
  const answering = useAnswering(props);
  const { busy, failure, first, run, open, show, id, post } = answering;
  const qc = useQueryClient();
  const c = entry.conversation;
  const notice = Number(entry.id);
  const read = (unread: boolean) => markNotices([notice], unread).then(() => noticesChanged(qc));
  const send = (text: string) => void run("answer", async () => {
    await post(text);
    await read(false).catch(() => undefined);
    return { text: "Your answer was sent." };
  }, true);
  const settle = () => run("read", async () => {
    await read(false);
    return { text: "No answer needed.", undo: () => read(true) };
  });
  return (
    <>
      <Why who={who}>mentioned you.</Why>
      {c?.said && <Words text={c.said} />}
      {c && <Newest conversation={c} nameOf={nameOf} />}
      {open ? <AnswerBox props={props} answering={answering} onSend={send} /> : (
        <>
          <Trouble failure={failure} first={first} />
          <Actions>
            {c && <Button type="button" disabled={busy !== ""} onClick={() => show(true)}>Answer</Button>}
            <Button type="button" variant="outline" busy={busy === "read" && "Saving…"} onClick={() => void settle()}>No answer needed</Button>
            {c && <Whole id={id} about={c.about.name || entry.title} onConversation={onConversation} />}
          </Actions>
        </>
      )}
    </>
  );
}

/** The reader said that something is wrong, and somebody says it is fixed. */
export function ValidationRow(props: RowProps) {
  const { entry, who, first: name, onConversation, onDone } = props;
  const answering = useAnswering(props);
  const { busy, failure, first, run, open, show } = answering;
  const c = entry.conversation;
  const id = c?.id ?? entry.id;
  const yes = () => run("yes", async () => {
    const { undo } = await sayWhetherFixed(id, "validated");
    return { text: `You confirmed the fix. ${name} will be notified in 10 minutes.`, undo: undoOf(undo) };
  });
  const no = (reason: string) => void run("no", async () => {
    await sayWhetherFixed(id, "disputed", reason);
    show(false);
    onDone({ text: `Reopened. ${name} was notified.` });
  }, true);
  return (
    <>
      <Why who={who}>says this is fixed. Please confirm.</Why>
      {c && <WhatWasWrong conversation={c} />}
      {open ? (
        <WriteBox label="What is still wrong?" help={`${name} is notified, and the feedback is reopened.`} missing="Describe what is still wrong." max={MESSAGE_MOST} send="Send" sending="Sending…" busy={busy !== ""} failure={failure} first={first} onSend={no} onClose={() => show(false)} />
      ) : (
        <>
          <Trouble failure={failure} first={first} />
          <Actions>
            <Button type="button" busy={busy === "yes" && "Saving…"} onClick={() => void yes()}>Yes, fixed</Button>
            <Button type="button" variant="outline" disabled={busy !== ""} onClick={() => show(true)}>No…</Button>
            <Whole id={id} about={entry.title} onConversation={onConversation} />
          </Actions>
        </>
      )}
    </>
  );
}

/** What the reader wrote, and what whoever fixed it says to it. */
function WhatWasWrong({ conversation: { said, reply, asked } }: { conversation: WaitingConversation }) {
  return (
    <>
      {said && <Small>You wrote: <Quote text={said} /></Small>}
      {reply?.said && (!asked || reply.by === asked.by) && <Words text={reply.said} />}
    </>
  );
}

/** The conversations could not be read this time, but this one can still be opened. */
function Unread({ entry, who, onConversation }: RowProps) {
  return (
    <>
      <Why who={who}>sent you a message.</Why>
      <Actions><Button type="button" onClick={() => onConversation(entry.id)}>Open conversation</Button></Actions>
    </>
  );
}
