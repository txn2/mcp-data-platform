import { useEffect, useState } from "react";

import { useCancelDesktopSignIn, useConfirmDesktopSignIn, useDesktopSignIn, type BackToApp, type DesktopSignIn } from "@/api/portal/hooks/desktop";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { faultOf, whyNotSignedIn } from "@/lib/signInWords";
import { Buttons, Card, GateTitle, Waiting } from "@/pages/gate/Frame";
import { NoAnswer } from "@/pages/gate/SignIn";
import { APP } from "./downloads";

type Asked = Extract<DesktopSignIn, { state: "ask" }>;
type Failed = Extract<DesktopSignIn, { state: "failed" }>;
/** The button that was pressed is gone, so the cursor goes to what the page says now. */
const toTitle = () => requestAnimationFrame(() => document.querySelector<HTMLElement>("main h1")?.focus());

type Answer = { is: "canceled" } | { is: "over" } | { is: "yes"; back: BackToApp };

/** Where the browser is after the organization's sign-in: whether the app may be signed in as this person (#3720). */
export function ConfirmSignIn({ portal }: { portal: string }) {
  const { data, error, refetch } = useDesktopSignIn();
  const [answer, setAnswer] = useState<Answer>();
  if (answer?.is === "yes") return <Done back={answer.back} portal={portal} />;
  if (answer?.is === "canceled") return <Canceled />;
  if (error) return <NoAnswer problem="down" name={portal} onRetry={refetch} />;
  if (!data) return <Waiting title={`Sign in to ${APP}`} says="Loading…" />;
  if (data.state === "over" || answer) return <Over />;
  return data.state === "failed" ? <NotSignedIn of={data} /> : <Ask of={data} onAnswer={(now) => { setAnswer(now); toTitle(); }} />;
}

function Ask({ of, onAnswer }: { of: Asked; onAnswer: (answer: Answer) => void }) {
  const confirm = useConfirmDesktopSignIn();
  const cancel = useCancelDesktopSignIn();
  const yes = () => confirm.mutate(of.token, {
    onSuccess: (back) => {
      if (!back) return onAnswer({ is: "over" });
      onAnswer({ is: "yes", back });
      window.location.assign(back.open);
    },
  });
  // It ends by itself when the server cannot be told.
  const no = () => cancel.mutate(of.token, { onSettled: () => onAnswer({ is: "canceled" }) });
  return (
    <Card>
      <GateTitle>Sign in to {APP} as {of.name || of.email}?</GateTitle>
      <dl className="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-4 gap-y-1.5 rounded-md border bg-background px-3 py-2.5">
        <dt className="text-muted-foreground">Account</dt><dd><bdi>{of.email}</bdi></dd>
        <dt className="text-muted-foreground">Computer</dt><dd><bdi>{of.device}</bdi></dd>
      </dl>
      <p>Continue only if you started this sign-in in {APP} on this computer.</p>
      {confirm.isError && <div role="alert"><Note tone="warn" className="text-sm"><b>You are not signed in yet.</b> Something went wrong. Select Continue to try again.</Note></div>}
      <Buttons>
        <Button type="button" size="lg" busy={confirm.isPending && "Continuing…"} onClick={yes}>Continue</Button>
        <Button type="button" size="lg" variant="outline" busy={cancel.isPending && "Canceling…"} onClick={no}>Cancel</Button>
      </Buttons>
      <p className="text-sm text-muted-foreground">Not your account? <a href={of.other} className="inline-block py-3 text-link underline underline-offset-2 md:py-1">Use another account</a></p>
    </Card>
  );
}

function Done({ back, portal }: { back: BackToApp; portal: string }) {
  const [late, setLate] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setLate(true), back.seconds * 1000);
    return () => clearTimeout(timer);
  }, [back]);
  return (
    <Card>
      <GateTitle>You can go back to {APP}</GateTitle>
      <p>{portal} opens there. You can close this page.</p>
      {late ? <p>If the app did not open, go to {APP} and select Sign in again.</p> : (
        <>
          <p>If the app did not open, use this button. It works for {back.seconds === 60 ? "one minute" : `${back.seconds} seconds`}.</p>
          <Buttons><Button asChild size="lg" variant="outline"><a href={back.open}>Open {APP}</a></Button></Buttons>
        </>
      )}
    </Card>
  );
}

function Canceled() {
  return (
    <Card>
      <GateTitle>The sign-in was canceled</GateTitle>
      <p>{APP} is not signed in. To sign in after all, go to the app and select Sign in. You can close this page.</p>
    </Card>
  );
}

function Over() {
  return (
    <Card>
      <GateTitle>This sign-in is no longer valid</GateTitle>
      <p>It took too long, or it was already used. To sign in, go to {APP} and select Sign in again.</p>
    </Card>
  );
}

function NotSignedIn({ of }: { of: Failed }) {
  const [at] = useState(() => new Date());
  return (
    <Card>
      <div role="alert"><Note tone="warn" className="text-sm"><b>Sign-in failed.</b> {whyNotSignedIn(faultOf(of.error) ?? "failed", undefined, at)}</Note></div>
      <GateTitle>Sign in to {APP}</GateTitle>
      {of.again
        ? <><p>{APP} is waiting for you to sign in.</p><Buttons><Button asChild size="lg"><a href={of.again}>Try again</a></Button></Buttons></>
        : <p>Go to {APP} and select Sign in again.</p>}
    </Card>
  );
}
