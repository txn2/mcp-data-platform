import { useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { LinkEndField } from "./LinkEndField";
import { DEFAULT_LIFETIME, type LinkEnd } from "./model";
import { because } from "./usePeopleChanges";

/** PublicQuestion is asked before anyone with the link can open the item: what that means, and until when. */
export function PublicQuestion({ name, again, onClose, onTurnOn }: { name: string; /** The last link has ended. */ again: boolean; onClose: () => void; onTurnOn: (end: LinkEnd) => Promise<void> }) {
  const [end, setEnd] = useState<LinkEnd>({ after: DEFAULT_LIFETIME, date: "" });
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const safe = useRef<HTMLButtonElement>(null);
  const turnOn = async () => {
    if (busy) return;
    setBusy(true);
    setFailure("");
    try {
      await onTurnOn(end);
      onClose();
    } catch (e) {
      setFailure(`It was not saved. ${because(e)} The link is as it was.`);
      setBusy(false);
    }
  };
  return (
    <Sheet
      open
      kind="question"
      title="Let anyone with the link open this?"
      busy={busy}
      failure={failure}
      safe={safe}
      startAt="title"
      onClose={onClose}
      onSubmit={() => void turnOn()}
      footer={
        <>
          <Button ref={safe} type="button" variant="outline" className="max-md:order-last" disabled={busy} onClick={onClose}>Cancel</Button>
          <Button type="submit" busy={busy && "Turning on…"}>Turn on</Button>
        </>
      }
    >
      <p>Anyone who gets the link can view <b className="text-foreground"><bdi>{name.length > 80 ? `${name.slice(0, 80)}…` : name || "this"}</bdi></b> without signing in, and can forward it. They cannot change it.</p>
      {again && <p>This makes a new link. The one that stopped working stays off, so send the new one.</p>}
      <div className="text-foreground"><LinkEndField value={end} onChange={setEnd} /></div>
    </Sheet>
  );
}
