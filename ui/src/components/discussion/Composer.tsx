import { useEffect, useImperativeHandle, useRef, useState, type ReactNode, type Ref } from "react";

import { useDiscussionPlace } from "@/api/portal/hooks/discussion";
import type { Written } from "@/api/portal/hooks/itemTalk";
import type { FeedbackTarget } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { whyNot } from "@/lib/discussion";
import { toast } from "@/lib/toast";
import { useLatest } from "@/lib/useLatest";
import { plural } from "@/lib/values";
import { MessageField } from "./MessageField";
import { useWriting } from "./useWriting";

export interface ComposerHandle {
  /** Puts what somebody said into the box, as a quote. */
  quote: (text: string) => void;
  focus: () => void;
}

interface ComposerProps {
  ref?: Ref<ComposerHandle>;
  target: FeedbackTarget;
  /** What is not posted is kept under this for the person, also when the page is closed. */
  draft: string;
  /** What it starts with, where nothing was kept. */
  start?: string;
  label: string;
  placeholder: string;
  /** The button that sends it. */
  send: string;
  rows?: number;
  /** A comment that is there is changed: it is sent once it is another one, and always has a text. */
  changing?: boolean;
  /** The version of the comment that is changed, as it was begun from. */
  over?: string;
  /** The text is not Markdown, so nothing offers to format it. */
  plain?: boolean;
  /** The people in the conversation, offered first after an @. */
  near?: string[];
  /** The cursor goes here at once. */
  focus?: boolean;
  /** One line until somebody goes to write in it. */
  small?: boolean;
  /** What else can be done with the message, such as posting it and resolving. */
  also?: { label: string; onSend: (message: Written) => Promise<unknown> };
  /** Throws when it was not posted: the text then stays. */
  onSend: (message: Written) => Promise<unknown>;
  /** Called once it is given up. Leave it out where the box always stays. */
  onCancel?: () => void;
  /** Something is written now, which makes a small box higher. */
  onStart?: () => void;
  /** Why it was not sent, where more is known than the reason the server gives. */
  sayWhy?: (error: unknown) => ReactNode;
}

const quoted = (text: string) => `${text.split("\n").map((l) => `> ${l}`).join("\n")}\n\n`;
const sayNotSent = (error: unknown): ReactNode => `It was not sent: ${whyNot(error)} Your text is still here.`;

/** Sends what is written, and says what became of it. */
function useSending({ target, onSend, changing, sayWhy = sayNotSent }: ComposerProps, writing: ReturnType<typeof useWriting>) {
  const folder = useDiscussionPlace(target)?.folder;
  const [state, setState] = useState<{ busy?: boolean; why?: ReactNode }>({});
  const { text, files, changed, empty, sendable, attachments } = writing;
  const ready = sendable && !state.busy && !empty && (!changing || (changed && text.trim() !== ""));
  const send = (how = onSend) => {
    if (!ready) return;
    const uploaded = files.ready.filter((f) => !f.library).length;
    setState({ busy: true });
    how({ body: text.trim(), ...attachments }).then(
      () => {
        setState({});
        writing.posted(text);
        if (uploaded > 0) toast({ text: `${plural(uploaded, "file")} kept in Resources, in ${folder}` });
      },
      (e: unknown) => setState({ why: sayWhy(e) }),
    );
  };
  return { ...state, ready, send, hush: () => state.why && setState({}) };
}

/** A message being written, with what sends it. Nothing typed is lost without asking. */
export function Composer(props: ComposerProps) {
  const { target, focus = false, small = false, onCancel, onStart } = props;
  const area = useRef<HTMLTextAreaElement>(null);
  const writing = useWriting(props);
  const { text, setText, files, changed } = writing;
  const sending = useSending(props, writing);
  const [asking, setAsking] = useState(false);
  const [opened, setOpened] = useState(false);
  useImperativeHandle(props.ref, () => ({
    quote: (said) => {
      setText((was) => `${was && !was.endsWith("\n") ? `${was}\n\n` : was}${quoted(said)}`);
      requestAnimationFrame(() => toEnd(area.current));
    },
    focus: () => toEnd(area.current),
  }), [setText]);
  useEffect(() => {
    if (focus) toEnd(area.current);
  }, [focus]);
  const started = useLatest(onStart);
  useEffect(() => {
    if (changed) started.current?.();
  }, [changed, started]);

  const giveUp = () => {
    setAsking(false);
    writing.giveUp();
    onCancel?.();
  };
  const cancel = () => (changed ? setAsking(true) : onCancel?.());
  return (
    <div className="contents" onFocus={() => small && setOpened(true)}>
      <MessageField
        target={target}
        label={props.label}
        placeholder={props.placeholder}
        rows={props.rows}
        near={props.near}
        plain={props.plain}
        folded={small && !changed && !opened}
        low={small}
        files={files}
        notes={writing.notes}
        areaRef={area}
        value={text}
        onChange={(t) => { setText(t); sending.hush(); }}
        onSend={() => sending.send()}
        onEscape={onCancel && cancel}
        failure={sending.why}
      >
        <Buttons {...props} sending={sending} onCancel={onCancel && cancel} />
      </MessageField>
      {asking && <AskToDrop onKeep={() => { setAsking(false); requestAnimationFrame(() => area.current?.focus()); }} onDrop={giveUp} />}
    </div>
  );
}

/** What sends the message, and the way to give it up. */
function Buttons({ send, also, sending, onCancel }: Pick<ComposerProps, "send" | "also" | "onCancel"> & { sending: ReturnType<typeof useSending> }) {
  return (
    <>
      {onCancel && <Button type="button" variant="ghost" disabled={sending.busy} onClick={onCancel}>Cancel</Button>}
      {also && <Button type="button" variant="outline" disabled={!sending.ready} onClick={() => sending.send(also.onSend)}>{also.label}</Button>}
      <Button type="button" busy={sending.busy && "Sending…"} disabled={!sending.ready} onClick={() => sending.send()}>{send}</Button>
    </>
  );
}

function toEnd(el: HTMLTextAreaElement | null) {
  el?.focus();
  el?.setSelectionRange(el.value.length, el.value.length);
}

/** Asks before a message that was not sent is lost. */
export function AskToDrop({ onKeep, onDrop }: { onKeep: () => void; onDrop: () => void }) {
  return (
    <Sheet
      open
      kind="small"
      title="Throw away what you wrote?"
      dirty={false}
      onClose={onKeep}
      footer={<><Button type="button" variant="outline" onClick={onDrop}>Throw it away</Button><Button type="button" onClick={onKeep}>Keep writing</Button></>}
    >
      <p>It was not sent.</p>
    </Sheet>
  );
}
