import * as React from "react";

import { sayWhen } from "@/lib/values";
import { Button } from "./button";
import { RadioField } from "./choice-field";
import { Form } from "./form";
import { Note } from "./say";
import { TextAreaField } from "./text-field";

/** The most the server takes. */
const LONGEST = 1000;

export type AskState = "" | "busy" | "failed" | "limit";
export type LookState = "" | "busy" | "same" | "unknown";
/** To look at it, or to change it too. */
export type Wanted = "viewer" | "editor";

export interface AccessAskProps {
  /** Who reads and answers it: a person's name. Left out, it is the administrators. */
  reader?: string;
  /** To look or to change can be chosen. Without it there is only one thing to ask for. */
  chooses?: boolean;
  wanted: Wanted;
  onWanted: (wanted: Wanted) => void;
  /** More of what the person has already: nobody can guess what, so the text is needed. */
  more?: boolean;
  /** The request that waits for an answer. */
  sent?: { at: Date; until?: Date; message?: string; wanted?: Wanted };
  /** How the last one ended. */
  last?: { how: "declined" | "expired"; by?: string; at: Date; reason?: string };
  asking: AskState;
  message: string;
  onMessage: (message: string) => void;
  onAsk: () => void;
  onTakeBack: () => void;
  takingBack?: boolean;
  looking: LookState;
  onLook: () => void;
  /** Beside the buttons: another way on. */
  children?: React.ReactNode;
}

/** Asking for access, the request that waits, and the answer that came. */
export function AccessAsk(props: AccessAskProps) {
  const { sent, asking, looking, children } = props;
  const box = React.useRef<HTMLDivElement>(null);
  const waits = Boolean(sent);
  const was = React.useRef(waits);
  // What was pressed is gone, so the cursor goes to what stands there now.
  React.useEffect(() => {
    if (was.current === waits) return;
    was.current = waits;
    box.current?.focus();
  }, [waits]);
  return (
    <div ref={box} tabIndex={-1} className="grid w-full min-w-0 grid-cols-[minmax(0,1fr)] gap-2.5 text-left wrap-anywhere outline-none">
      <p role="status" className="font-semibold empty:hidden">
        {looking === "same" && "Looked just now: no change."}
        {looking === "unknown" && "Could not look. Try again."}
      </p>
      {sent ? <Sent {...props} sent={sent} /> : asking === "limit" ? <Limit>{children}</Limit> : <Ask {...props} />}
    </div>
  );
}

const Ways = ({ children }: { children: React.ReactNode }) => <div className="flex flex-wrap items-center gap-2">{children}</div>;

function Limit({ children }: { children: React.ReactNode }) {
  return (
    <>
      <Note tone="warn"><b>You asked for this three times today.</b> You can ask again tomorrow.</Note>
      <Ways>{children}</Ways>
    </>
  );
}

const FOR_WHAT: Record<Wanted, string> = { viewer: ", to look at it", editor: ", to change it" };

function Sent({ reader, chooses, sent, looking, onLook, onTakeBack, takingBack = false }: AccessAskProps & { sent: NonNullable<AccessAskProps["sent"]> }) {
  return (
    <>
      <Note>
        <b>You asked {sayWhen(sent.at)}{chooses && sent.wanted && FOR_WHAT[sent.wanted]}.</b> {reader ? `${reader} was` : "The administrators were"} told. The answer comes to your Inbox, and by email if you have that on.
        {sent.until && ` Without one, the request ends ${sayWhen(sent.until)}, and you can ask again.`}
        {sent.message && <div className="mt-2 whitespace-pre-wrap">You wrote: “{sent.message}”</div>}
      </Note>
      <Ways>
        <Button type="button" variant="outline" busy={looking === "busy" && "Looking…"} onClick={onLook}>Look again</Button>
        <Button type="button" variant="ghost" busy={takingBack && "Taking it back…"} onClick={onTakeBack}>Take it back</Button>
      </Ways>
    </>
  );
}

function Last({ how, by, at, reason }: NonNullable<AccessAskProps["last"]>) {
  if (how === "expired") return <Note><b>Your last request ended without an answer</b> {sayWhen(at)}. You can ask again.</Note>;
  return <Note tone="warn"><b>{by ? `${by} declined` : "It was declined"} {sayWhen(at)}.</b> {reason && `“${reason}” `}You can ask again.</Note>;
}

const WANTS = [{ value: "viewer", label: "To look at it" }, { value: "editor", label: "To change it too" }] as const;

const askWord = (asking: AskState, more: boolean) => (asking === "failed" ? "Try again" : more ? "Send the request" : "Ask for access");

function Ask({ chooses, wanted, onWanted, last, asking, onAsk, more = false, children, ...text }: AccessAskProps) {
  const busy = asking === "busy";
  return (
    <>
      {last && <Last {...last} />}
      <Form className="w-full gap-3" onSubmit={() => { if (!busy) onAsk(); }}>
        {chooses && <RadioField label="What do you need?" options={[...WANTS]} value={wanted} onChange={onWanted} />}
        <Message {...text} more={more} />
        {asking === "failed" && <Note tone="error"><b>It was not sent.</b> Your text is still here.</Note>}
        <Ways>
          <Button type="submit" busy={busy && "Asking…"}>{askWord(asking, more)}</Button>
          {children}
        </Ways>
      </Form>
    </>
  );
}

function Message({ reader, more, message, onMessage }: Pick<AccessAskProps, "reader" | "more" | "message" | "onMessage">) {
  return (
    <TextAreaField
      label={more ? "What do you need, and for what?" : "Why do you need access?"}
      help={reader ? `${reader} reads it. For example: “For the meeting on Monday.”` : "The administrators read it. Name your team and what you want to do."}
      required={more}
      missing="Say what you need."
      max={LONGEST}
      value={message}
      onChange={onMessage}
    />
  );
}
