import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { useGoing } from "./useGoing";

/** What the question says and does. Something typed keeps the page, so signing in opens beside it. */
export function SignedOutQuestion({ open, typed, onSignIn }: { open: boolean; typed: boolean; onSignIn: () => void }) {
  const { going, go } = useGoing(onSignIn);
  return (
    <Sheet
      kind="question"
      open={open}
      // There is nothing to go back to without signing in.
      onClose={() => {}}
      title="Your session has expired"
      footer={<Button type="button" busy={going && !typed && "Opening…"} onClick={typed ? onSignIn : go}>Sign in</Button>}
    >
      <p>Sign in again to continue. {typed ? "Your changes are kept while this page stays open." : "You will return to this page."}</p>
    </Sheet>
  );
}
