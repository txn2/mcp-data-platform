import type { MailboxLook } from "@/api/admin/hooks/webhookEditor";
import { SwitchField } from "@/components/ui/choice-field";
import { DurationField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { TextField } from "@/components/ui/text-field";
import { Fact, Facts } from "@/components/ui/values";
import { plural } from "@/lib/values";
import { wrongAllowed } from "./checks";
import { useSourceEditor } from "./context";
import { DAY, GMAIL, waitsForPerson } from "./draft";
import type { MailService } from "./mailbox";
import { Card, LinesField, useNumbers } from "./parts";

const anyFolder = (text: string) => (text ? "" : "Type a folder.");

/** The name that the check of the sender is signed with. Mail can carry a forged one, so it has to be known. */
function CheckedBy({ service }: { service: MailService }) {
  const { draft, start, imap } = useSourceEditor();
  const name = draft.config.imap?.trusted_authserv_id ?? "";
  if (service === "gmail") {
    return (
      <div>
        <Facts><Fact label="Name that the mail server signs its check with">{name || GMAIL.signs}</Fact></Facts>
        <p className="text-xs text-muted-foreground">Gmail always uses this name.</p>
      </div>
    );
  }
  const later = waitsForPerson(start, draft) || !draft.enabled;
  return (
    <TextField
      label="Name that your mail server signs its check with" required={!later} max={253} example="mx.example.com" missing="Type the name, or let the portal sign in and find it." value={name} onChange={(v) => imap({ trusted_authserv_id: v })}
      help={later
        ? "The source can be saved without it. It is needed to turn it on. The portal can look for it when the password is there."
        : "The portal finds it when it signs in and there is a message in the mailbox. Otherwise open the source of a message and look for “Authentication-Results”. The name comes right after it."}
    />
  );
}

const EARLIER = "Messages that are already there are taken too.";

/** Chosen from the folders that a sign-in found, and typed before there was one. */
function FoldersField({ look }: { look?: MailboxLook }) {
  const { draft, imap } = useSourceEditor();
  const found = look?.state === "works" ? look.folders?.map((f) => ({ id: f.name, name: f.name, detail: plural(f.messages, "message") })) : undefined;
  const words = found
    ? { items: found, missing: "Choose at least one folder.", help: EARLIER }
    : { missing: "Type at least one folder, such as INBOX.", help: `As the mail server calls them. INBOX is the main one. ${EARLIER}` };
  return <LinesField label="Folders" word={["folder", "folders"]} example="INBOX" wrong={anyFolder} value={draft.config.imap?.folders ?? []} onChange={(folders) => imap({ folders })} {...words} />;
}

/** Which messages become events. */
export function TakenCard({ look, service }: { look?: MailboxLook; service: MailService }) {
  const { draft, imap } = useSourceEditor();
  const number = useNumbers();
  const checks = draft.config.imap?.require_auth_pass ?? true;
  return (
    <Card title="What is taken">
      <FoldersField look={look} />
      <LinesField
        label="Allowed senders" word={["sender", "senders"]} example="invoices@example.com" missing="Type at least one sender." wrong={wrongAllowed} value={draft.config.imap?.allow_senders ?? []} onChange={(allow_senders) => imap({ allow_senders })}
        help="An address, or a whole domain such as @example.com. That does not include @mail.example.com. Mail from anyone else is counted and not stored."
      />
      <SwitchField label="Leave out mail with a forged sender" help="Only mail that your mail server has found to be genuine is taken." value={checks} onChange={(require_auth_pass) => imap({ require_auth_pass })} />
      {checks ? <CheckedBy service={service} /> : <Note tone="warn" title="Anyone can write an allowed address into a message.">Such a message then becomes an event.</Note>}
      <DurationField label="Look for new mail every" required min={15} max={DAY} units={["s", "m", "h"]} example="1 minute" {...number("imap", "poll_seconds")} />
    </Card>
  );
}
