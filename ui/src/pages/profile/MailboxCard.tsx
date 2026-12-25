import { useId, useState } from "react";

import { ApiError } from "@/api/portal/client";
import { useSetMailboxPassword, useTryMailboxPassword, type MailboxPasswordCard, type TriedPassword } from "@/api/portal/hooks/mailboxPasswords";
import { PersonName } from "@/components/patterns/Person";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { SecretField } from "@/components/ui/secret-field";
import { SheetButtons } from "@/components/ui/sheet-buttons";
import { Sheet } from "@/components/ui/sheet";
import { Status } from "@/components/ui/status";
import { sayDate } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";

const LONGEST_BYTES = 64 * 1024;
const YOUR_PART = "You are done. An administrator still has to turn on reading.";

const isElsewhere = (error: Error | null) => error instanceof ApiError && error.status === 403;
/** The card shows another mailbox by now, so the password is typed again for that one. */
const isOtherMailbox = (error: Error | null) => error instanceof ApiError && error.status === 409;

/** Saves a password and tries it at once. */
function useEntering(card: MailboxPasswordCard, onDone: () => void) {
  const [replaced, setReplaced] = useState(false);
  const save = useSetMailboxPassword(card);
  const trying = useTryMailboxPassword(card.source);
  const send = (password: string) => {
    const had = card.set;
    save.mutate(password, {
      onSuccess: () => {
        setReplaced(had);
        onDone();
        trying.mutate();
      },
      onError: (error) => { if (isElsewhere(error) || isOtherMailbox(error)) onDone(); },
    });
  };
  return { save, trying, replaced, send, elsewhere: isElsewhere(save.error) || isElsewhere(trying.error) };
}

type Entering = ReturnType<typeof useEntering>;

/** A mailbox that an administrator asked the reader to enter the password of (#3129). */
export function MailboxCard({ card, named }: { card: MailboxPasswordCard; /** Which one it is comes first, where there are several. */ named: boolean }) {
  const id = useId();
  const [open, setOpen] = useState(false);
  const done = () => {
    setOpen(false);
    // The card says how it went, so the cursor goes there.
    requestAnimationFrame(() => document.getElementById(id)?.focus());
  };
  const entering = useEntering(card, done);
  const { save, elsewhere } = entering;
  const start = () => {
    save.reset();
    setOpen(true);
  };
  return (
    <SectionCard
      id={id}
      tabIndex={-1}
      className="outline-none"
      title={named ? <><span className="wrap-anywhere">{card.source}</span>: password for a mailbox</> : "Password for a mailbox"}
      action={!card.set && !elsewhere && <Status tone="warn" word="Needed" />}
    >
      {elsewhere
        ? <Note tone="warn" title="An administrator has asked someone else for this password.">Yours was not saved, and you have nothing more to do here.</Note>
        : <Asked card={card} entering={entering} onEnter={start} />}
      {open && <EnterPassword card={card} busy={save.isPending} failure={save.error ? `The password was not saved: ${save.error.message}` : undefined} onSend={entering.send} onClose={() => setOpen(false)} />}
    </SectionCard>
  );
}

function Asked({ card, entering: { save, trying, replaced }, onEnter }: { card: MailboxPasswordCard; entering: Entering; onEnter: () => void }) {
  const done = card.set && trying.data?.outcome !== "refused";
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-3 wrap-anywhere">
      <p>The portal reads the emails that arrive at <b>{card.username}</b> ({card.host}) for “{card.source}”. An administrator asked you to enter the password.</p>
      {isOtherMailbox(save.error) && <Note tone="warn" title="The password was not saved.">{save.error!.message}</Note>}
      <HowItStands card={card} trying={trying} replaced={replaced} />
      <Button type="button" variant={done ? "outline" : "default"} disabled={trying.isPending} onClick={onEnter}>{card.set ? "Replace the password…" : "Enter the password…"}</Button>
    </div>
  );
}

function HowItStands({ card, trying, replaced }: { card: MailboxPasswordCard; trying: Entering["trying"]; replaced: boolean }) {
  if (trying.isPending) return <p role="status" className="text-muted-foreground"><Status tone="go" word="Trying to sign in to the mailbox…" /></p>;
  if (trying.error) {
    return (
      <Note tone="warn" title="The password is saved, but it could not be tried.">
        {trying.error.message}
        <div className="mt-2"><Button type="button" variant="outline" onClick={() => trying.mutate()}>Try again</Button></div>
      </Note>
    );
  }
  if (trying.data) return <div role="status"><Tried tried={trying.data} enabled={card.enabled} replaced={replaced} /></div>;
  return card.set ? <Entered card={card} /> : null;
}

function Tried({ tried, enabled, replaced }: { tried: TriedPassword; enabled: boolean; replaced: boolean }) {
  if (tried.works) return <Note title="The password works.">{enabled ? "The portal uses it the next time it looks for emails." : YOUR_PART}</Note>;
  if (tried.outcome === "unreachable") return <Note tone="warn" title="The password is saved, but it could not be tried.">{tried.message}</Note>;
  return <Note tone="error" title="The mailbox did not accept the password.">{replaced ? "It has replaced the old one, so no emails are read until you enter the right one." : "Check it and enter it again."}</Note>;
}

function Entered({ card }: { card: MailboxPasswordCard }) {
  const me = useAuthStore((s) => s.user?.email);
  const by = card.set_by ?? "";
  return (
    <p className="text-muted-foreground">
      Entered{by && <> by {by === me ? "you" : <PersonName email={by} you="you" />}</>}{card.set_at && ` on ${sayDate(new Date(card.set_at))}`}.{!card.enabled && ` ${YOUR_PART}`}
    </p>
  );
}

function EnterPassword({ card, busy, failure, onSend, onClose }: { card: MailboxPasswordCard; busy: boolean; failure?: string; onSend: (password: string) => void; onClose: () => void }) {
  const [password, setPassword] = useState<string | null>("");
  return (
    <Sheet
      open
      kind="small"
      title={card.set ? "Replace the password" : "Enter the password"}
      about={`${card.username} (${card.host})`}
      onClose={onClose}
      dirty={Boolean(password)}
      busy={busy}
      failure={failure}
      onSubmit={() => onSend(password ?? "")}
      footer={<SheetButtons busy={busy} onClose={onClose}>Save and try it</SheetButtons>}
    >
      <SecretField
        label="Password of the mailbox"
        required
        stored={false}
        missing="Type the password."
        help="It is stored encrypted and cannot be shown again. Only the portal uses it, to read this mailbox."
        check={(v) => (new Blob([v]).size > LONGEST_BYTES ? "This is too long for a password. It can have up to 64 KB." : "")}
        value={password}
        onChange={setPassword}
      />
    </Sheet>
  );
}
