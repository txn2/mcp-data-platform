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
  { value: "gmail", label: "Gmail or Google Workspace", help: "Needs an app password. The Google account makes it when sign-in in two steps is on." },
  { value: "microsoft", label: "Microsoft 365", reason: "Not possible. It takes no password from other programs, and the portal can only sign in with one." },
  { value: "other", label: "Another one", help: "You need the address of its mail server (IMAP)." },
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
        <ListField label="Encryption" required options={[{ value: "tls", label: "TLS from the start" }, { value: "starttls", label: "STARTTLS" }]} value={tls} onChange={(v) => imap({ tls: v as typeof tls, port: portFor(v as typeof tls, m?.port) })} />
        <NumberField label="Port" required plain min={1} max={65535} example="993" help="Usually 993, or 143 with STARTTLS." value={m?.port === undefined ? fallback : m.port} onChange={(port) => imap({ port })} />
      </div>
    </>
  );
}

const MOVED = "The mail server or the user changed. The stored password is only used with the server and the user it was entered for, so enter it again.";

function PasswordField({ gmail }: { gmail: boolean }) {
  const { draft, start, set } = useSourceEditor();
  const moved = start.secret === null && serverMoved(start, draft);
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2">
      {moved && <Note tone="warn">{MOVED}</Note>}
      <SecretField
        label={gmail ? "App password" : "Password"} required missing="Enter the password." help="After saving, nobody can read it here."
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
        label="Who has the password" required missing="Choose the person who has the password." source={source} value={setter ? setter.toLowerCase() : null}
        known={setter ? [{ id: setter.toLowerCase(), name: name ?? setter, email: setter, icon: Mail }] : []} onChange={(v, item) => auth({ secret_setter: item?.email ?? v ?? "" })}
      />
      <p className="text-xs text-muted-foreground">
        {usable ? `${by ? `${by} entered the stored password. ` : ""}It is used until ${name ?? "this person"} enters a new one.` : "The source stays off until the password is there and you turn it on."}
      </p>
    </div>
  );
}

function CertificateField() {
  const { draft, imap } = useSourceEditor();
  const text = draft.config.imap?.tls_ca_bundle_pem ?? "";
  return (
    <FormFold label="The mail server has a certificate of your own company" open={text !== ""}>
      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] justify-items-start gap-2">
        <TextAreaField className="w-full" label="Own certificate authority" rows={4} max={65_536} code example="-----BEGIN CERTIFICATE-----" help="Only if your company signs the certificate of the mail server itself." check={wrongCertificate} value={text} onChange={(v) => imap({ tls_ca_bundle_pem: v })} />
        <TextFileButton accept=".pem,.crt,.cer,.txt" onText={(v) => imap({ tls_ca_bundle_pem: v })}>Choose a file</TextFileButton>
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
      <RadioField label="Mail service" required options={SERVICES} value={service} onChange={choose} />
      {service === "other" && <ServerFields />}
      <TextField label="User" required max={254} example="invoices@example.com" help="Usually the whole address." value={draft.auth.username ?? ""} onChange={(username) => auth({ username })} />
      <SegmentField
        label="Who enters the password?" help="Another person gets a field for it on their Profile page. You do not see it." required value={person ? "person" : "me"} options={[{ value: "me", label: "I do, now" }, { value: "person", label: "Another person" }]}
        onChange={(v) => auth({ secret_setter: v === "person" ? (start.auth.secret_setter ?? "") : undefined })}
      />
      <div data-part="password" className="min-w-0">{person ? <WhoseField /> : <PasswordField gmail={service === "gmail"} />}</div>
      {service === "other" && <CertificateField />}
    </Card>
  );
}
