import type { SourcePage } from "@/api/admin/hooks/webhookList";
import type { WebhookIMAP, WebhookSourceDetail } from "@/api/admin/types";
import { Person } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { DURATION, SIZE, sayQuantity } from "@/lib/quantity";
import { sayWhen } from "@/lib/values";
import { Few } from "@/pages/connections/parts";
import { sourceAt } from "../words";
import { Known, Part } from "./parts";
import type { FactOf } from "./senderFacts";

const FEW = 4;
const [MESSAGE, ATTACHMENT, TOTAL] = [10, 25, 100].map((mb) => mb * 1_048_576) as [number, number, number];

const Password = ({ auth: { secret_set: set, secret_set_by: by, secret_set_at: at } }: { auth: WebhookSourceDetail["source"]["auth"] }) => {
  if (!set) return <>Not there yet</>;
  return <div className="flex flex-wrap items-center gap-x-1.5">Entered{at && ` ${sayWhen(new Date(at))}`}{by && <> by <Person email={by} /></>}</div>;
};

function Forged({ require_auth_pass: checks = true, trusted_authserv_id: server }: WebhookIMAP) {
  if (!checks) return <><b className="text-warn">Is taken too.</b> The check is turned off</>;
  return <>Is left out.{server ? ` The check of ${server} counts` : " The name of the mail server that checks is not set yet"}</>;
}

const sayEvery = (seconds = 60) => sayQuantity(seconds, DURATION).replace(/^1 /, "");
const size = (bytes: number | undefined, usual: number) => sayQuantity(bytes || usual, SIZE);

/** The mailbox that is read, and which messages are taken. */
export function MailboxCard({ source, detail, go }: { source: SourcePage; detail: WebhookSourceDetail; go: (path: string) => void }) {
  const { auth, config: { imap } } = detail.source;
  if (!imap) return null;
  const facts: FactOf[] = [
    ["Address", auth.username ?? ""],
    ["Mail server", `${imap.host}, port ${imap.port ?? (imap.tls === "starttls" ? 143 : 993)}, ${imap.tls === "starttls" ? "STARTTLS" : "TLS"}`],
    ["Password", <Password auth={auth} />],
    ["Allowed senders", <Few items={imap.allow_senders} few={FEW} idOf={(s) => s}>{(s) => <li className="wrap-anywhere">{s}</li>}</Few>],
    ["Forged mail", Forged(imap)],
    ["Looks for new mail", `Every ${sayEvery(imap.poll_seconds)}`],
    ["Sizes", `Up to ${size(imap.max_message_bytes, MESSAGE)} of text, attachments up to ${size(imap.max_attachment_bytes, ATTACHMENT)}, ${size(imap.max_total_bytes, TOTAL)} in all`],
  ];
  return (
    <Part title="Mailbox">
      <Known facts={facts} />
      <div><Button type="button" variant="link" className="px-0" onClick={() => go(`${sourceAt(source.name, "edit")}?at=password`)}>{auth.secret_set ? "Replace the password" : "Enter the password"}</Button></div>
    </Part>
  );
}
