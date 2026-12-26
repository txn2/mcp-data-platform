import { useEffect, useRef, useState } from "react";

import type { FeedbackTarget } from "@/api/portal/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { MentionTextarea } from "@/components/feedback/MentionTextarea";
import { Button } from "@/components/ui/button";
import { Form } from "@/components/ui/form";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { useCopy } from "@/lib/useCopy";
import type { First } from "./useAnswer";

export interface WriteBoxProps {
  label: string;
  help: string;
  /** The word on the button that sends it. */
  send: string;
  sending: string;
  /** Sends without a text too. */
  optional?: boolean;
  /** What to say when nothing was written. */
  missing?: string;
  max: number;
  /** Colleagues can be named, among those who can open this. */
  names?: FeedbackTarget;
  destructive?: boolean;
  busy: boolean;
  failure: string;
  first: First | null;
  /** What was asked is answered, so the text can only be copied. */
  over?: boolean;
  onSend: (text: string) => void;
  onClose: () => void;
}

/** A text for somebody, written in the row it answers. Nothing typed is lost without asking. */
export function WriteBox(props: WriteBoxProps) {
  const { label, busy, optional, missing = "Write something first.", failure, first, over, onSend, onClose } = props;
  const [text, setText] = useState("");
  const [wrong, setWrong] = useState("");
  const [asking, setAsking] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const typed = text.trim() !== "";
  useUnsavedChangesGuard(typed);
  useEffect(() => box.current?.querySelector("textarea")?.focus(), []);
  const send = () => {
    if (busy || over) return;
    if (!typed && !optional) return setWrong(missing);
    onSend(text.trim());
  };
  const close = () => (typed && !over ? setAsking(true) : onClose());
  const press = (e: React.KeyboardEvent) => {
    if (asking || busy) return;
    const sends = e.key === "Enter" && (e.metaKey || e.ctrlKey);
    if (!sends && e.key !== "Escape") return;
    e.stopPropagation();
    if (sends) box.current?.querySelector("form")?.requestSubmit();
    else close();
  };
  const write = (next: string) => {
    setText(next);
    setWrong("");
  };
  return (
    <div ref={box} onKeyDown={press} className="rounded-md bg-muted p-3">
      <Form onSubmit={send} className="gap-2.5" aria-label={label}>
        <Field {...props} text={text} wrong={wrong} onText={write} />
        {first && <Faster first={first} over={over} />}
        {failure && <Note tone="error"><b>It was not saved.</b> {failure} Your text is still here.</Note>}
        <Buttons {...props} text={text} onClose={close} />
      </Form>
      <ConfirmDialog open={asking} onOpenChange={setAsking} title="Leave what you typed?" description="Your answer is not sent yet." confirmLabel="Leave it" cancelLabel="Keep writing" onConfirm={() => { setAsking(false); onClose(); }} />
    </div>
  );
}

function Field({ label, help, max, optional, missing, names, text, wrong, onText }: WriteBoxProps & { text: string; wrong: string; onText: (text: string) => void }) {
  if (!names) return <TextAreaField label={label} help={help} rows={3} max={max} required={!optional} missing={missing} value={text} onChange={onText} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <b className="font-semibold" aria-hidden>{label}</b>
      <span className="text-xs text-muted-foreground">{help}</span>
      <MentionTextarea target={names} value={text} onChange={onText} rows={3} aria-label={label} />
      {wrong && <p role="alert" className="text-destructive">{wrong}</p>}
    </div>
  );
}

/** Somebody else was faster while this was being written. */
function Faster({ first, over }: { first: First; over?: boolean }) {
  return (
    <Note tone="warn" title={first.text}>
      {first.said && <p className="my-1 whitespace-pre-wrap">“{first.said}”</p>}
      {over ? "Nothing is left to answer. Your text is still here, so you can copy it." : "Your text is still here and was not sent."}
    </Note>
  );
}

const sendWord = ({ send, failure, first }: WriteBoxProps) => (first ? "Send it too" : failure ? "Try again" : send);

function Buttons(props: WriteBoxProps & { text: string }) {
  const { busy, sending, destructive, first, over, text, onClose } = props;
  const { copied, copy } = useCopy();
  return (
    <div className="flex flex-wrap items-center gap-2">
      {over && first
        ? text.trim() && <Button type="button" onClick={() => copy(text)}>{copied === "yes" ? "Copied" : "Copy my text"}</Button>
        : <Button type="submit" variant={destructive ? "destructive" : "default"} busy={busy && sending}>{sendWord(props)}</Button>}
      <Button type="button" variant="ghost" disabled={busy} onClick={onClose}>{first ? "Close" : "Cancel"}</Button>
    </div>
  );
}
