import { useContext, useRef, useState, type ReactNode } from "react";
import { ChevronRight } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import type { SessionProblem } from "@/stores/auth";
import { Buttons, Card, GateTitle, InsideAPage, Waiting } from "./Frame";
import { KeyForm } from "./KeyForm";
import { useGoing } from "./useGoing";
import { whyNoAnswer, whyNotSignedIn, type SignInFault } from "@/lib/signInWords";

/** While the portal looks whether the browser is signed in already. */
export function Checking() {
  return <Waiting title="Signing in" says="Checking your sign-in…" />;
}

/** On the way to the organization's sign-in, which opens by itself. */
export function Leaving({ onGo }: { onGo: () => void }) {
  return (
    <Waiting title="Redirecting to your organization’s sign-in page" says="This takes a moment.">
      <p className="text-sm text-muted-foreground">
        Not redirected? <Button type="button" variant="link" className="px-1" onClick={onGo}>Open the sign-in page</Button>
      </p>
    </Waiting>
  );
}

/** The portal does not answer, or it failed. Nobody is asked to sign in to that. */
export function NoAnswer({ problem, name, help, onRetry }: {
  problem: Exclude<SessionProblem, "">;
  name: string;
  help?: string;
  /** Looks again. This page is gone afterwards when the portal answers. */
  onRetry: () => Promise<unknown>;
}) {
  const [state, setState] = useState<"" | "busy" | "still">("");
  const { title, text } = whyNoAnswer(problem, name, help);
  const retry = async () => {
    setState("busy");
    await onRetry();
    setState("still");
  };
  return (
    <Card>
      <GateTitle says={title}>{title}</GateTitle>
      {text.map((t) => <p key={t}>{t}</p>)}
      <Buttons><Button type="button" size="lg" busy={state === "busy" && "Trying…"} onClick={() => void retry()}>Try again</Button></Buttons>
      <p role="status" className="text-sm text-soft-foreground empty:hidden">{state === "still" && "Still unavailable. Try again in a few minutes."}</p>
    </Card>
  );
}

/** The button to the organization's sign-in, which leaves this page. */
function AccountButton({ label, onGo }: { label: string; onGo: () => void }) {
  const { going, go } = useGoing(onGo);
  return <Button type="button" size="lg" wrap className="min-h-field text-center" busy={going && "Opening…"} onClick={go}>{label}</Button>;
}

/** The key, one line away where most people sign in with an account. */
function KeyBehindALine({ open, onUse }: { open: boolean; onUse: (key: string) => Promise<void> }) {
  const at = useRef<HTMLDetailsElement>(null);
  const toCursor = () => {
    if (at.current?.open) at.current.querySelector("input")?.focus();
  };
  return (
    <details ref={at} open={open} onToggle={toCursor} className="group">
      <summary className="inline-flex min-h-control cursor-pointer list-none items-center gap-1 rounded-sm text-link outline-none focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
        <ChevronRight aria-hidden className="size-4 transition-transform group-open:rotate-90 motion-reduce:transition-none" />Sign in with an access key
      </summary>
      <div className="pt-2"><KeyForm main={false} onUse={onUse} /></div>
    </details>
  );
}

export interface SignInProps {
  name: string;
  /** The deployment's own line. */
  welcome?: string;
  /** Where the person goes afterwards, when it is not the start of the portal. */
  after?: string;
  /** The last try ended without a sign-in. */
  fault?: SignInFault | null;
  /** The session they had is over. */
  signedOut?: boolean;
  help?: string;
  /** Signing in through the organization, where the deployment has that. */
  account?: { label: string; onGo: () => void };
  /** Signing in with a key, where that is offered. */
  accessKey?: { onUse: (key: string) => Promise<void>; /** The address asked for it. */ open?: boolean };
}

function WhyHere({ fault, signedOut, help }: Pick<SignInProps, "fault" | "signedOut" | "help">): ReactNode {
  const [at] = useState(() => new Date());
  if (fault) return <div role="alert"><Note tone="warn" className="text-sm"><b>Sign-in failed.</b> {whyNotSignedIn(fault, help, at)}</Note></div>;
  return signedOut ? <div role="alert"><Note className="text-sm">Your session has expired. Sign in again.</Note></div> : null;
}

/** Everyone's way in. Most press one button; a few have a key. */
export function SignIn({ name, welcome, after, account, accessKey, ...why }: SignInProps) {
  const alone = !useContext(InsideAPage);
  return (
    <Card>
      <WhyHere {...why} />
      <GateTitle>Sign in to {name}</GateTitle>
      {welcome && <p>{welcome}</p>}
      {after && <p>{after}</p>}
      {account && <Buttons><AccountButton {...account} /></Buttons>}
      {accessKey && (account ? <KeyBehindALine open={accessKey.open ?? false} onUse={accessKey.onUse} /> : <KeyForm main start={alone} onUse={accessKey.onUse} />)}
    </Card>
  );
}
