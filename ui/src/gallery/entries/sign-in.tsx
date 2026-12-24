import { useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { Frame, InsideAPage } from "@/pages/gate/Frame";
import { Checking, Leaving, NoAnswer, SignIn, type SignInProps } from "@/pages/gate/SignIn";
import { SignedOutQuestion } from "@/pages/gate/SignedOutQuestion";
import { resolvePortalLogo } from "@/lib/portalLogo";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

const wait = (ms = 700) => new Promise<void>((done) => setTimeout(done, ms));
const nothing = () => {};

/** Every key is refused here, but one that starts with "good". */
async function tryKey(key: string) {
  await wait();
  if (!key.startsWith("good")) throw new Error("This key does not work. It may be mistyped, or it was revoked. Press Show to check it.");
}

function Page({ name = "Acme Data", help, children }: { name?: string; help?: string; children: ReactNode }) {
  return (
    <InsideAPage.Provider value={true}>
      <div className="overflow-hidden rounded-lg border"><Frame brand={{ name, logo: resolvePortalLogo(undefined, document.documentElement.classList.contains("dark")) }} help={help}>{children}</Frame></div>
    </InsideAPage.Provider>
  );
}

const ACCOUNT = { label: "Sign in with your work account", onGo: nothing };

function In({ name = "Acme Data", ...props }: Partial<SignInProps>) {
  return <Page name={name} help={props.help}><SignIn name={name} account={ACCOUNT} accessKey={{ onUse: tryKey }} {...props} /></Page>;
}

function Meanwhile({ typed }: { typed: boolean }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>{typed ? "Sign out with something typed" : "Sign out"}</Button>
      <SignedOutQuestion open={open} typed={typed} onSignIn={() => setOpen(false)} />
    </>
  );
}

export const signIn: GalleryEntry = {
  id: "sign-in",
  title: "The sign-in page",
  covers: [],
  use: "The page before the portal. Most people press one button. An access key is one line away, or the only way in where a deployment has no accounts.",
  avoid: "Do not ask a person to sign in when the portal does not answer. Say that it does not.",
  specimens: [
    { name: "With an account, or a key", show: () => <In welcome="Reports and data for the stores of Acme." /> },
    { name: "With an account only", show: () => <In accessKey={undefined} /> },
    { name: "With a key only", show: () => <In account={undefined} /> },
    { name: "The address asked for the key", show: () => <In accessKey={{ onUse: tryKey, open: true }} /> },
    { name: "On the way to an approval request", show: () => <In after="After that the approval request opens." /> },
    { name: "Signed out", show: () => <In signedOut after="After that you are back where you were." /> },
    { name: "Refused by the organization", show: () => <In fault="denied" help="data-team@example.com" /> },
    { name: "Not set up correctly", show: () => <In fault="invalid" /> },
    { name: "Took too long", show: () => <In fault="slow" /> },
    { name: "Failed on the way back", show: () => <In fault="failed" help="data-team@example.com" /> },
    { name: "Looking", show: () => <Page><Checking /></Page> },
    { name: "On the way to the organization", show: () => <Page><Leaving onGo={nothing} /></Page> },
    { name: "Cannot be reached", show: () => <Page><NoAnswer problem="down" name="Acme Data" onRetry={() => wait()} /></Page> },
    { name: "Something went wrong", show: () => <Page help="data-team@example.com"><NoAnswer problem="failed" name="Acme Data" help="data-team@example.com" onRetry={() => wait()} /></Page> },
    { name: "Signed out while a page is open", show: () => <div className="flex flex-wrap gap-2"><Meanwhile typed={false} /><Meanwhile typed /></div> },
    { name: "The longest", show: () => <In name={LONG_NAME} welcome={`${LONG_NAME} ${LONG_WORD}`} account={{ label: LONG_NAME, onGo: nothing }} help={`${LONG_WORD}@example.com`} fault="failed" /> },
  ],
};
