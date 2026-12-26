import { Mail } from "lucide-react";

import { useName } from "@/api/portal/hooks/names";
import { TextFileButton, wrongCertificate } from "@/pages/connections/editor/PemOf";
import { ListField, RadioField, SegmentField, type Option } from "@/components/ui/choice-field";
import { FormFold } from "@/components/ui/form-fold";
import { PickOneField } from "@/components/ui/picker";
import { NumberField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { SecretField } from "@/components/ui/secret-field";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { usePeopleSource } from "@/lib/pickerPeople";
import { tidyHost, wrongMailHost } from "./checks";
import { useSourceEditor } from "./context";
import { byPerson, serverMoved, USUAL_MAILBOX } from "./draft";
import { chooseService, portFor, type MailService } from "./mailbox";
import { Card } from "./parts";

const SERVICES: Option<MailService>[] = [
  { value: "gmail", label: "Gmail or Google Workspace", help: "Requires an app password. You can create one in the Google account if 2-Step Verification is turned on." },
  { value: "microsoft", label: "Microsoft 365", reason: "Not supported. Microsoft 365 does not allow other programs to sign in with a password." },
  { value: "other", label: "Other", help: "You need the address of the mail server (IMAP)." },
];

function ServerFields() {
  const { draft: { config: { imap: m } }, imap } = useSourceEditor();
  const tls = m?.tls ?? "tls";
  const fallback = portFor(tls, undefined) ?? USUAL_MAILBOX.port;
  return (
    <>
      <div className="min-w-0" onBlur={() => m?.host && tidyHost(m.host) !== m.host && imap({ host: tidyHost(m.host) })}>
        <TextField label="Mail server" required max={253} example="imap.example.com" value={m?.host ?? ""} onChange={(host) => imap({ host })} check={(v) => wrongMailHost(tidyHost(v))} />
      </div>
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-5 md:grid-cols-2">
        <ListField label="Encryption" required options={[{ value: "tls", label: "TLS" }, { value: "starttls", label: "STARTTLS" }]} value={tls} onChange={(v) => imap({ tls: v as typeof tls, port: portFor(v as typeof tls, m?.port) })} />
        <NumberField label="Port" required plain min={1} max={65535} example="993" help="Usually 993 for TLS or 143 for STARTTLS." value={m?.port === undefined ? fallback : m.port} onChange={(port) => imap({ port })} />
      </div>
    </>
  );
}

const MOVED = "The mail server or the username was changed. Enter the password again. The stored password is used only with the server and username it was entered for.";

function PasswordField({ gmail }: { gmail: boolean }) {
  const { draft, start, set } = useSourceEditor();
  const moved = start.secret === null && serverMoved(start, draft);
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2">
      {moved && <Note tone="warn">{MOVED}</Note>}
      <SecretField
        label={gmail ? "App password" : "Password"} required missing="Enter the password." help="It cannot be viewed after you save the source."
        stored={start.secret === null && !moved && "Saved with this source"} value={moved ? (draft.secret ?? "") : draft.secret} onChange={(secret) => set({ secret })}
      />
    </div>
  );
}

function WhoseField() {
  const { draft, start, auth, saved } = useSourceEditor();
  const source = usePeopleSource();
  const setter = draft.auth.secret_setter ?? "";
  const name = useName(setter);
  const by = useName(saved?.auth.secret_set_by);
  const usable = start.secret === null && !serverMoved(start, draft);
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1">
      <PickOneField
        label="Person with the password" required missing="Choose a person." source={source} value={setter ? setter.toLowerCase() : null}
        known={setter ? [{ id: setter.toLowerCase(), name: name ?? setter, email: setter, icon: Mail }] : []} onChange={(v, item) => auth({ secret_setter: item?.email ?? v ?? "" })}
      />
      <p className="text-xs text-muted-foreground">
        {usable ? `${by ? `The stored password was entered by ${by}. ` : ""}It is used until ${name ?? "this person"} enters a new one.` : "The source stays off until the password is entered and you turn it on."}
      </p>
    </div>
  );
}

function CertificateField() {
  const { draft, imap } = useSourceEditor();
  const text = draft.config.imap?.tls_ca_bundle_pem ?? "";
  return (
    <FormFold label="The mail server uses a private certificate" open={text !== ""}>
      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] justify-items-start gap-2">
        <TextAreaField className="w-full" label="Certificate authority" rows={4} max={65_536} code example="-----BEGIN CERTIFICATE-----" help="Required only if the certificate of the mail server was issued by your own organization." check={wrongCertificate} value={text} onChange={(v) => imap({ tls_ca_bundle_pem: v })} />
        <TextFileButton accept=".pem,.crt,.cer,.txt" onText={(v) => imap({ tls_ca_bundle_pem: v })}>Choose file</TextFileButton>
      </div>
    </FormFold>
  );
}

/** The mailbox, its user, and who enters the password (#3492). */
export function MailboxCard({ service, onService }: { service: MailService; onService: (service: MailService) => void }) {
  const { draft, start, auth, imap } = useSourceEditor();
  const person = byPerson(draft);
  const choose = (next: MailService) => {
    onService(next);
    imap(chooseService(start, next));
  };
  return (
    <Card title="Mailbox">
      <RadioField label="Mail provider" required options={SERVICES} value={service} onChange={choose} />
      {service === "other" && <ServerFields />}
      <TextField label="Username" required max={254} example="invoices@example.com" help="Usually the full email address." value={draft.auth.username ?? ""} onChange={(username) => auth({ username })} />
      <SegmentField
        label="Password entered by?" help="Another person can enter the password on the Profile page. It is not shown to you." required value={person ? "person" : "me"} options={[{ value: "me", label: "Me, now" }, { value: "person", label: "Another person" }]}
        onChange={(v) => auth({ secret_setter: v === "person" ? (start.auth.secret_setter ?? "") : undefined })}
      />
      <div data-part="password" className="min-w-0">{person ? <WhoseField /> : <PasswordField gmail={service === "gmail"} />}</div>
      {service === "other" && <CertificateField />}
    </Card>
  );
}
