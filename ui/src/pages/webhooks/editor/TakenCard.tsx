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

const anyFolder = (text: string) => (text ? "" : "Enter a folder.");

/** The name that the check of the sender is signed with. Mail can carry a forged one, so it has to be known. */
function CheckedBy({ service }: { service: MailService }) {
  const { draft, start, imap } = useSourceEditor();
  const name = draft.config.imap?.trusted_authserv_id ?? "";
  if (service === "gmail") {
    return (
      <div>
        <Facts><Fact label="Authentication server name (authserv-id)">{name || GMAIL.signs}</Fact></Facts>
        <p className="text-xs text-muted-foreground">This name is always used by Gmail.</p>
      </div>
    );
  }
  const later = waitsForPerson(start, draft) || !draft.enabled;
  return (
    <TextField
      label="Authentication server name (authserv-id)" required={!later} max={253} example="mx.example.com" missing="Enter the name, or test the connection to find it." value={name} onChange={(v) => imap({ trusted_authserv_id: v })}
      help={later
        ? "You can save the source without this name, but you need it to turn the source on. You can find it with a connection test after the password is entered."
        : "The connection test finds it if the mailbox contains a message. You can also open the source of a message and look for “Authentication-Results”. The name follows directly after it."}
    />
  );
}

const EARLIER = "Existing messages are also imported.";

/** Chosen from the folders that a sign-in found, and typed before there was one. */
function FoldersField({ look }: { look?: MailboxLook }) {
  const { draft, imap } = useSourceEditor();
  const found = look?.state === "works" ? look.folders?.map((f) => ({ id: f.name, name: f.name, detail: plural(f.messages, "message") })) : undefined;
  const words = found
    ? { items: found, missing: "Choose at least one folder.", help: EARLIER }
    : { missing: "Enter at least one folder, such as INBOX.", help: `Enter the names used by the mail server. INBOX is the main folder. ${EARLIER}` };
  return <LinesField label="Folders" word={["folder", "folders"]} example="INBOX" wrong={anyFolder} value={draft.config.imap?.folders ?? []} onChange={(folders) => imap({ folders })} {...words} />;
}

/** Which messages become events. */
export function TakenCard({ look, service }: { look?: MailboxLook; service: MailService }) {
  const { draft, imap } = useSourceEditor();
  const number = useNumbers();
  const checks = draft.config.imap?.require_auth_pass ?? true;
  return (
    <Card title="Accepted messages">
      <FoldersField look={look} />
      <LinesField
        label="Allowed senders" word={["sender", "senders"]} example="invoices@example.com" missing="Enter at least one sender." wrong={wrongAllowed} value={draft.config.imap?.allow_senders ?? []} onChange={(allow_senders) => imap({ allow_senders })}
        help="An address, or a whole domain such as @example.com. Subdomains such as @mail.example.com are not included. Mail from other senders is counted but not stored."
      />
      <SwitchField label="Reject mail with a forged sender" help="Only mail that passed the authentication check of your mail server (DMARC) is accepted." value={checks} onChange={(require_auth_pass) => imap({ require_auth_pass })} />
      {checks ? <CheckedBy service={service} /> : <Note tone="warn" title="The sender address of a message can be forged.">These messages also become events.</Note>}
      <DurationField label="Check for new mail every" required min={15} max={DAY} units={["s", "m", "h"]} example="1 minute" {...number("imap", "poll_seconds")} />
    </Card>
  );
}
