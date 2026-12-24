import { CircleCheck, LoaderCircle, TriangleAlert } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Form } from "@/components/ui/form";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { nameInTitle } from "@/lib/question";
import { sayWhen } from "@/lib/values";
import { GoHome, Line, Refusal, Ways } from "./Refusal";

/** The most the server takes. */
const LONGEST = 1000;

export type AskState = "" | "busy" | "failed" | "limit";

export interface ItemRefusalProps {
  noun: string;
  /** Left out where the server does not say what it is called. */
  name?: string;
  owner: string;
  me?: string;
  /** The request that waits for an answer. */
  sent?: { at: Date; until: Date; message?: string };
  asking: AskState;
  message: string;
  onMessage: (message: string) => void;
  onAsk: () => void;
  looking: "" | "busy" | "same" | "unknown";
  onLook: () => void;
  onSwitch: () => void;
}

function Sent({ owner, sent, looking, onLook }: { sent: NonNullable<ItemRefusalProps["sent"]> } & Pick<ItemRefusalProps, "owner" | "looking" | "onLook">) {
  return (
    <>
      <Note>
        <b>You asked {sayWhen(sent.at)}.</b> {owner} was told. The answer comes to your Inbox, and by email if you have that on.
        {" "}Without one, the request ends {sayWhen(sent.until)}, and you can ask again.
        {sent.message && <div className="mt-2 whitespace-pre-wrap">You wrote: “{sent.message}”</div>}
      </Note>
      <Ways><Button type="button" variant="outline" busy={looking === "busy" && "Looking…"} onClick={onLook}>Look again</Button></Ways>
    </>
  );
}

function Ask({ owner, asking, message, onMessage, onAsk, onSwitch }: Pick<ItemRefusalProps, "owner" | "asking" | "message" | "onMessage" | "onAsk" | "onSwitch">) {
  const busy = asking === "busy";
  return (
    <Form className="w-full gap-3" onSubmit={() => { if (!busy) onAsk(); }}>
      <TextAreaField label="Why do you need access?" help={<>{owner} reads it. For example: “For the meeting on Monday.”</>} max={LONGEST} value={message} onChange={onMessage} />
      {asking === "failed" && <Note tone="error"><b>It was not sent.</b> Your text is still here.</Note>}
      <Ways>
        <Button type="submit" busy={busy && "Asking…"}>{asking === "failed" ? "Try again" : "Ask for access"}</Button>
        <Button type="button" variant="ghost" onClick={onSwitch}>Use another account</Button>
      </Ways>
    </Form>
  );
}

/** A thing that belongs to someone else: whose it is, and a way to ask them. */
export function ItemRefusal({ noun, name, owner, me, sent, asking, looking, onLook, ...ask }: ItemRefusalProps) {
  const again =
    asking === "limit" ? (
      <>
        <Note tone="warn"><b>You asked for this three times today.</b> You can ask again tomorrow.</Note>
        <Ways>
          <GoHome />
          <Button type="button" variant="ghost" onClick={ask.onSwitch}>Use another account</Button>
        </Ways>
      </>
    ) : (
      <Ask owner={owner} asking={asking} {...ask} />
    );
  return (
    <Refusal left says={sent ? "sent" : "ask"} title={name ? <>You cannot open {nameInTitle(name, noun)} yet</> : "You cannot open this yet"}>
      <p className="text-soft-foreground">It belongs to {owner}.{me && <> You are signed in as {me}.</>}</p>
      <p role="status" className="font-semibold empty:hidden">
        {looking === "same" && "Looked just now: no change."}
        {looking === "unknown" && "Could not look. Try again."}
      </p>
      {sent ? <Sent owner={owner} sent={sent} looking={looking} onLook={onLook} /> : again}
    </Refusal>
  );
}

export function ItemChecking() {
  return (
    <Refusal icon={null} busy title="One moment">
      <p role="status" className="flex items-center gap-2"><LoaderCircle aria-hidden className="size-4 animate-spin motion-reduce:animate-none" />Looking whether you can open this…</p>
    </Refusal>
  );
}

export function ItemNotChecked({ busy, onRetry }: { busy: boolean; onRetry: () => void }) {
  return (
    <Refusal icon={TriangleAlert} title="This could not be checked">
      <Line>We do not know yet whether you can open it. The connection may have been lost for a moment.</Line>
      <Ways><Button type="button" busy={busy && "Looking…"} onClick={onRetry}>Try again</Button></Ways>
    </Refusal>
  );
}

export function ItemOpenNow({ onOpen }: { onOpen: () => void }) {
  return (
    <Refusal icon={CircleCheck} title="It is open to you now" says="open">
      <Ways><Button type="button" onClick={onOpen}>Open it</Button></Ways>
    </Refusal>
  );
}
