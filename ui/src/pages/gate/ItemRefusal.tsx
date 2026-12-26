import type { ReactNode } from "react";
import { CircleCheck, LoaderCircle, TriangleAlert } from "lucide-react";

import { Button } from "@/components/ui/button";
import { nameInTitle } from "@/lib/question";
import { Line, Refusal, Ways } from "./Refusal";

/** A thing that belongs to someone else: whose it is, and `children` to ask them. */
export function ItemRefusal({ noun, name, owner, left = false, me, children }: {
  noun: string;
  /** Left out where the server does not say what it is called. */
  name?: string;
  /** Left out where the server does not say whose it is. */
  owner?: string;
  /** Nobody who works here owns it any more. */
  left?: boolean;
  me?: string;
  children: ReactNode;
}) {
  return (
    <Refusal left title={name ? <>You cannot open {nameInTitle(name, noun)} yet</> : "You cannot open this yet"}>
      <p className="text-soft-foreground">{left ? "Its owner no longer works here, so an administrator will answer." : `It belongs to ${owner || "somebody else"}.`}{me && <> You are signed in as {me}.</>}</p>
      {children}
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
