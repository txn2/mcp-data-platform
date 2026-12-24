import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Buttons, Card, GateTitle } from "./Frame";
import type { Looking } from "./useLookAgain";

/** What looking again came to, for a page that stays. */
export function Looked({ looking }: { looking: Looking }) {
  return (
    <p role="status" className="text-soft-foreground empty:hidden">
      {looking.state === "same" && "Looked just now: no change."}
      {looking.state === "unknown" && "Could not look. Try again."}
    </p>
  );
}

/** The button that asks whether access was given in the meantime. */
export function LookAgainButton({ looking, variant = "outline", size }: { looking: Looking; variant?: "default" | "outline"; size?: "lg" }) {
  return <Button type="button" variant={variant} size={size} busy={looking.state === "busy" && "Looking…"} onClick={looking.look}>Look again</Button>;
}

/**
 * An account that signed in and that nobody has given anything yet. Not the
 * sign-in page: the identity provider accepted this account and would bring it
 * straight back here. The way on is an administrator, and the address to name.
 */
export function NotYet({ name, email, help, looking, onSwitch }: {
  name: string;
  email?: string;
  help?: string;
  looking: Looking;
  onSwitch: () => void;
}) {
  const [entering, setEntering] = useState(false);
  const open = looking.state === "open";
  const enter = () => {
    setEntering(true);
    looking.enter();
  };
  if (open) {
    return (
      <Card>
        <GateTitle says="open">You have access now</GateTitle>
        <Buttons><Button type="button" size="lg" busy={entering && "Opening…"} onClick={enter}>Go on</Button></Buttons>
      </Card>
    );
  }
  return (
    <Card>
      <GateTitle says="closed">You do not have access yet</GateTitle>
      <p>{email ? <>You are signed in as <b>{email}</b>.</> : "You are signed in."} That worked. Nobody has given this account access to {name} so far.</p>
      <p>
        {help ? <>Write to <b>{help}</b></> : "Ask an administrator"} to get access{email && ", and name the address above"}. Then look again here.
      </p>
      {looking.state === "same" && <div role="status"><Note tone="warn" className="text-sm"><b>Still no access.</b> Looked just now.</Note></div>}
      {looking.state === "unknown" && <div role="status"><Note className="text-sm">Could not look. Try again.</Note></div>}
      <Buttons>
        <LookAgainButton looking={looking} variant="default" size="lg" />
        <Button type="button" variant="ghost" size="lg" onClick={onSwitch}>Use another account</Button>
      </Buttons>
    </Card>
  );
}
