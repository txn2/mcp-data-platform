import { useEffect, useRef, useState } from "react";
import { CircleCheck } from "lucide-react";

import { useName } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { Note, Say } from "@/components/ui/say";
import { nameInTitle } from "@/lib/question";
import { toast } from "@/lib/toast";
import { SENDERS } from "../senders";
import { addressOf, sourceAt } from "../words";
import { inAddress, kindOf, senderOf, waitsForPerson, type Draft } from "./draft";
import { CopyAddress } from "./StepsCard";
import type { SavedSource } from "./useSavingSource";

const COPY_NOW = "Copy the URL now. The secret in it cannot be shown again.";
const hasWhole = (draft: Draft) => inAddress(draft) && Boolean(draft.secret);

function WhileWaiting({ draft: { auth, config: { imap } } }: { draft: Draft }) {
  const setter = auth.secret_setter ?? "";
  const person = useName(setter) ?? setter;
  const named = imap?.trusted_authserv_id || imap?.require_auth_pass === false;
  return <>{person} can now enter the password on the Profile page. Turn on the source after that.{!named && " The authentication server name is also required."}</>;
}

function startsNow(draft: Draft): string {
  const kind = kindOf(draft);
  if (kind === "imap") return "The portal is checking the mailbox.";
  if (kind === "postgres") return "The source now receives events.";
  const sender = SENDERS[senderOf(draft)];
  if (sender?.tests) return `Enter the URL in ${sender.name} now. The portal answers the verification request.`;
  return "The source now receives events.";
}

/** What happens from now on, and what is left to do. */
function whatNow(draft: Draft, isNew: boolean, on: boolean): string {
  if (!on) return isNew ? "The source is off. Turn it on to receive events." : "The source is off.";
  return `${isNew ? startsNow(draft) : "The change applies immediately."}${hasWhole(draft) ? ` ${COPY_NOW}` : ""}`;
}

/** What the server warns of, in the words of the page. The password that is waited for is said above. */
function Warning({ text }: { text: string }) {
  if (/is off until/.test(text)) return null;
  if (/is disabled, so its/.test(text)) return <Note tone="warn" title="The database was not checked.">The database is checked when you turn on the source.</Note>;
  if (!/reading the partitions/.test(text)) return <Note tone="warn">{text}</Note>;
  return <Note tone="warn" title="The table responded slowly.">If this continues, event files are created late. Send this message to the administrator of Trino:<p className="mt-1 text-xs wrap-anywhere">{text}</p></Note>;
}

/** The address is what somebody needs next, after a new source or a new secret in it. */
const copiesNow = (draft: Draft, isNew: boolean) => kindOf(draft) === "http" && (isNew || hasWhole(draft));

/** Puts the earlier settings back. */
function UndoButton({ name, undo, onDone, onFail }: { name: string; undo: () => Promise<unknown>; onDone: () => void; onFail: (why: string) => void }) {
  const [undoing, setUndoing] = useState(false);
  const takeBack = async () => {
    setUndoing(true);
    try {
      await undo();
      toast({ text: `The previous settings of “${name}” were restored.` });
      onDone();
    } catch (error) {
      onFail((error as Error).message);
      setUndoing(false);
    }
  };
  return <Button type="button" variant="outline" busy={undoing && "Undoing…"} onClick={() => void takeBack()}>Undo</Button>;
}

/** After saving: what it does now and the next step (#3491 to #3493). */
export function SourceSaved({ saved: { source, undo }, start, draft, isNew, go }: { saved: SavedSource; start: Draft; draft: Draft; isNew: boolean; go: (path: string) => void }) {
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => box.current?.focus(), []);
  const [failed, setFailed] = useState("");
  const copies = copiesNow(draft, isNew);
  const open = () => go(sourceAt(source.name));
  return (
    <div ref={box} tabIndex={-1} className="grid grid-cols-[minmax(0,1fr)] gap-3 outline-none">
      <Say
        icon={CircleCheck} title={`${nameInTitle(source.name, "source")} was ${isNew ? "added" : "saved"}`}
        actions={<>
          {copies && <CopyAddress variant="default" address={addressOf(source.name)} draft={draft} />}
          <Button type="button" variant={copies ? "outline" : "default"} onClick={open}>Open source</Button>
          {undo && <UndoButton name={source.name} undo={undo} onDone={open} onFail={setFailed} />}
        </>}
      >
        {waitsForPerson(start, draft) ? <WhileWaiting draft={draft} /> : whatNow(draft, isNew, source.enabled)}
      </Say>
      {failed && <Note tone="error" title="The change could not be undone.">{failed}</Note>}
      {source.warnings?.map((w) => <Warning key={w} text={w} />)}
    </div>
  );
}
