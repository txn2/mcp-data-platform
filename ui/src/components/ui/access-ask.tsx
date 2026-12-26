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
        {looking === "same" && "You still do not have access."}
        {looking === "unknown" && "The status could not be loaded. Try again."}
      </p>
      {sent ? <Sent {...props} sent={sent} /> : asking === "limit" ? <Limit>{children}</Limit> : <Ask {...props} />}
    </div>
  );
}

const Ways = ({ children }: { children: React.ReactNode }) => <div className="flex flex-wrap items-center gap-2">{children}</div>;

function Limit({ children }: { children: React.ReactNode }) {
  return (
    <>
      <Note tone="warn"><b>You have reached the limit of three requests per day.</b> You can ask again tomorrow.</Note>
      <Ways>{children}</Ways>
    </>
  );
}

const FOR_WHAT: Record<Wanted, string> = { viewer: ", to view", editor: ", to edit" };

function Sent({ reader, chooses, sent, looking, onLook, onTakeBack, takingBack = false }: AccessAskProps & { sent: NonNullable<AccessAskProps["sent"]> }) {
  return (
    <>
      <Note>
        <b>Requested {sayWhen(sent.at)}{chooses && sent.wanted && FOR_WHAT[sent.wanted]}.</b> {reader ? `${reader} was` : "The administrators were"} notified. You will receive the answer in your Inbox and by email.
        {sent.until && ` The request expires ${sayWhen(sent.until)}.`}
        {sent.message && <div className="mt-2 whitespace-pre-wrap">You wrote: “{sent.message}”</div>}
      </Note>
      <Ways>
        <Button type="button" variant="outline" busy={looking === "busy" && "Checking…"} onClick={onLook}>Check again</Button>
        <Button type="button" variant="ghost" busy={takingBack && "Withdrawing…"} onClick={onTakeBack}>Withdraw request</Button>
      </Ways>
    </>
  );
}

function Last({ how, by, at, reason }: NonNullable<AccessAskProps["last"]>) {
  if (how === "expired") return <Note><b>Your last request expired without an answer</b> {sayWhen(at)}. You can ask again.</Note>;
  return <Note tone="warn"><b>{by ? `${by} declined` : "The request was declined"} {sayWhen(at)}.</b> {reason && `“${reason}” `}You can ask again.</Note>;
}

const WANTS = [{ value: "viewer", label: "To view" }, { value: "editor", label: "To edit" }] as const;

const askWord = (asking: AskState, more: boolean) => (asking === "failed" ? "Try again" : more ? "Send request" : "Request access");

function Ask({ chooses, wanted, onWanted, last, asking, onAsk, more = false, children, ...text }: AccessAskProps) {
  const busy = asking === "busy";
  return (
    <>
      {last && <Last {...last} />}
      <Form className="w-full gap-3" onSubmit={() => { if (!busy) onAsk(); }}>
        {chooses && <RadioField label="Access" options={[...WANTS]} value={wanted} onChange={onWanted} />}
        <Message {...text} more={more} />
        {asking === "failed" && <Note tone="error"><b>The request could not be sent.</b> Your text is kept.</Note>}
        <Ways>
          <Button type="submit" busy={busy && "Sending…"}>{askWord(asking, more)}</Button>
          {children}
        </Ways>
      </Form>
    </>
  );
}

function Message({ reader, more, message, onMessage }: Pick<AccessAskProps, "reader" | "more" | "message" | "onMessage">) {
  return (
    <TextAreaField
      label="Reason"
      help={reader ? `Shown to ${reader === "The owner" ? "the owner" : reader}. For example: “For the meeting on Monday.”` : "Shown to administrators. Include your team and what you want to do."}
      required={more}
      missing="Enter a reason."
      max={LONGEST}
      value={message}
      onChange={onMessage}
    />
  );
}
