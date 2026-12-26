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
    <Refusal left title={name ? <>You do not have access to {nameInTitle(name, noun)}</> : "You do not have access"}>
      <p className="text-soft-foreground">{left ? "The owner’s account is no longer active. An administrator will answer your request." : `Owner: ${owner || "unknown"}.`}{me && <> You are signed in as {me}.</>}</p>
      {children}
    </Refusal>
  );
}

export function ItemChecking() {
  return (
    <Refusal icon={null} busy title="Checking access">
      <p role="status" className="flex items-center gap-2"><LoaderCircle aria-hidden className="size-4 animate-spin motion-reduce:animate-none" />Checking whether you have access…</p>
    </Refusal>
  );
}

export function ItemNotChecked({ busy, onRetry }: { busy: boolean; onRetry: () => void }) {
  return (
    <Refusal icon={TriangleAlert} title="Your access could not be checked">
      <Line>Check your connection and try again.</Line>
      <Ways><Button type="button" busy={busy && "Checking…"} onClick={onRetry}>Try again</Button></Ways>
    </Refusal>
  );
}

export function ItemOpenNow({ onOpen }: { onOpen: () => void }) {
  return (
    <Refusal icon={CircleCheck} title="You now have access" says="open">
      <Ways><Button type="button" onClick={onOpen}>Open</Button></Ways>
    </Refusal>
  );
}
