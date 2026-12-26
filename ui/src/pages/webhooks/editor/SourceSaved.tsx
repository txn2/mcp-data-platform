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

const COPY_NOW = "Copy the address now. The secret in it cannot be shown again.";
const hasWhole = (draft: Draft) => inAddress(draft) && Boolean(draft.secret);

function WhileWaiting({ draft: { auth, config: { imap } } }: { draft: Draft }) {
  const setter = auth.secret_setter ?? "";
  const person = useName(setter) ?? setter;
  const named = imap?.trusted_authserv_id || imap?.require_auth_pass === false;
  return <>{person} can enter the password now, on their Profile page. Turn the source on when it is there.{!named && " It also needs the name that the mail server signs its check with."}</>;
}

function startsNow(draft: Draft): string {
  const kind = kindOf(draft);
  if (kind === "imap") return "The portal looks into the mailbox now.";
  if (kind === "postgres") return "The portal takes the events from now on.";
  const sender = SENDERS[senderOf(draft)];
  if (sender?.tests) return `Now enter the address in ${sender.name}. The portal answers its test.`;
  return "It takes events from now on.";
}

/** What happens from now on, and what is left to do. */
function whatNow(draft: Draft, isNew: boolean, on: boolean): string {
  if (!on) return isNew ? "It is off. Turn it on when it should take events." : "It is off.";
  return `${isNew ? startsNow(draft) : "It counts from now on."}${hasWhole(draft) ? ` ${COPY_NOW}` : ""}`;
}

/** What the server warns of, in the words of the page. The password that is waited for is said above. */
function Warning({ text }: { text: string }) {
  if (/is off until/.test(text)) return null;
  if (/is disabled, so its/.test(text)) return <Note tone="warn" title="The database was not checked.">The source is off, so the portal did not look into it. It does when you turn the source on.</Note>;
  if (!/reading the partitions/.test(text)) return <Note tone="warn">{text}</Note>;
  return <Note tone="warn" title="The portal was slow to read the table.">If this goes on, the files of the events are not made in time. Whoever runs Trino can put it right:<p className="mt-1 text-xs wrap-anywhere">{text}</p></Note>;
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
      toast({ text: `The earlier settings of “${name}” are back.` });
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
        icon={CircleCheck} title={`${nameInTitle(source.name, "source")} is ${isNew ? "added" : "saved"}`}
        actions={<>
          {copies && <CopyAddress variant="default" address={addressOf(source.name)} draft={draft} />}
          <Button type="button" variant={copies ? "outline" : "default"} onClick={open}>Open the source</Button>
          {undo && <UndoButton name={source.name} undo={undo} onDone={open} onFail={setFailed} />}
        </>}
      >
        {waitsForPerson(start, draft) ? <WhileWaiting draft={draft} /> : whatNow(draft, isNew, source.enabled)}
      </Say>
      {failed && <Note tone="error" title="It was not undone.">{failed}</Note>}
      {source.warnings?.map((w) => <Warning key={w} text={w} />)}
    </div>
  );
}
