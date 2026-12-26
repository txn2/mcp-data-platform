import type { OneConnection } from "@/api/admin/hooks/connectionList";
import { useName } from "@/api/portal/hooks/names";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import type { useSignIn } from "../signIn";
import { useEditor } from "./context";

function Now({ connection }: { connection?: OneConnection }) {
  const signIn = connection?.sign_in;
  const name = useName(signIn?.by);
  if (!signIn || signIn.state === "never") return <p>Nobody has signed in yet. Calls fail until someone has.</p>;
  if (signIn.state === "ended") return <p>The sign-in has ended. Calls fail until someone signs in again.</p>;
  return <p>{signIn.by ? <>Signed in by <bdi>{name}</bdi></> : "Signed in"}{signIn.at && <> <When at={signIn.at} /></>}.</p>;
}

function Start({ signIn, first, again, onSaveFirst }: { signIn: ReturnType<typeof useSignIn>; first: boolean; again: string; onSaveFirst: () => void }) {
  if (first) return <Button type="submit" variant="outline" onClick={onSaveFirst}>Save and sign in{again}</Button>;
  return <Button type="button" variant="outline" busy={signIn.going && "Opening the sign-in page…"} onClick={signIn.start}>Sign in{again}</Button>;
}

/** Beside a way where a person signs in: who did, and signing in with what is on the page (#3471). */
export function SignInCard({ signIn, first, onSaveFirst }: {
  signIn: ReturnType<typeof useSignIn>;
  /** There is something to save before anybody can sign in with it. */
  first: boolean;
  /** Called before the form is sent, so that the sign-in follows. */
  onSaveFirst: () => void;
}) {
  const { connection, way, moved } = useEditor();
  if (way !== "person") return null;
  const state = connection?.sign_in?.state ?? "never";
  const again = state === "never" ? "" : " again";
  return (
    <SectionCard title="Sign-in">
      <div className="grid justify-items-start gap-3">
        <Now connection={connection} />
        {moved && state === "ok" && <Note tone="warn">That was for the old address. After saving, someone has to sign in again.</Note>}
        {signIn.error && <Note tone="error" title="The sign-in could not be started.">{signIn.error}</Note>}
        <Start signIn={signIn} first={first} again={again} onSaveFirst={onSaveFirst} />
        <p className="text-xs text-muted-foreground">You sign in on the page of the other system, and come back here.</p>
      </div>
    </SectionCard>
  );
}
