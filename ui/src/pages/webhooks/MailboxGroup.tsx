import { useId } from "react";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import {
  ConfigField,
  ConfigGroup,
  ConfigSelect,
  ConfigToggle,
  PEMTextarea,
} from "@/pages/settings/connections/fields";
import { MAIL_LIMITS, type IMAPForm } from "./imapForm";
import type { WebhookForm } from "./webhookForm";

// MailboxGroup is an imap source's settings (#2247): the mail server, the
// mailbox's login, the folders read and whose mail becomes events. It takes
// the place of the authentication and events groups an http source has.

type Setter = <K extends keyof WebhookForm>(key: K) => (value: WebhookForm[K]) => void;

export function MailboxGroup({ form, creating, set }: { form: WebhookForm; creating: boolean; set: Setter }) {
  const m = form.imap;
  const setIMAP = <K extends keyof IMAPForm>(key: K) => (value: IMAPForm[K]) =>
    set("imap")({ ...m, [key]: value });
  return (
    <>
      <ConfigGroup title="Mail server">
        <div className="grid gap-3 sm:grid-cols-3">
          <ConfigField label="Host" required mono value={m.host} onChange={setIMAP("host")} placeholder="imap.example.com" />
          <ConfigSelect
            label="Encryption"
            value={m.tls}
            onChange={(v) => setIMAP("tls")(v as IMAPForm["tls"])}
            options={[
              { value: "tls", label: "TLS (IMAPS)" },
              { value: "starttls", label: "STARTTLS" },
            ]}
          />
          <ConfigField
            label="Port"
            type="number"
            value={m.port}
            onChange={setIMAP("port")}
            placeholder={m.tls === "starttls" ? "143" : "993"}
          />
        </div>
        <ConfigField label="Username" required value={form.username} onChange={set("username")} />
        <PasswordChoice form={form} creating={creating} set={set} />
        <PEMTextarea
          label="Certificate authorities to trust"
          value={m.caBundle}
          onChange={setIMAP("caBundle")}
          placeholder="-----BEGIN CERTIFICATE-----"
          help="Only for a server whose certificate a private CA signed. Empty trusts the system's authorities."
        />
        <p className="text-xs text-muted-foreground">
          The platform signs in, opens each folder read-only and never marks, moves or deletes a message. The
          mailbox is checked when the source is saved.
        </p>
      </ConfigGroup>

      <ConfigGroup title="What is read">
        <ListField
          label="Folders"
          value={m.folders}
          onChange={setIMAP("folders")}
          placeholder="INBOX"
          help="One per line. Each keeps its own place, so a message is read once."
        />
        <ListField
          label="Allowed senders"
          value={m.allowSenders}
          onChange={setIMAP("allowSenders")}
          placeholder={"no-reply@zoom.us\n@example.com"}
          help="One address or @domain per line. Mail from anyone else is counted and never stored."
        />
        <ConfigToggle
          label="Require an authenticated sender"
          help="Keep an allowed sender's mail only when the receiving server recorded an SPF, DKIM or DMARC pass for the From domain."
          checked={m.requireAuthPass}
          onChange={setIMAP("requireAuthPass")}
        />
        {m.requireAuthPass && (
          <ConfigField
            label="Receiving server id"
            required
            mono
            value={m.trustedAuthServID}
            onChange={setIMAP("trustedAuthServID")}
            placeholder="mx.example.com"
            help="The id the receiving server writes at the start of its Authentication-Results header. Only that header is read; a sender can write one too."
          />
        )}
        <div className="grid gap-3 sm:grid-cols-3">
          <ConfigField label="Check every (seconds)" type="number" value={m.pollSeconds} onChange={setIMAP("pollSeconds")} placeholder="60" />
        </div>
        <div className="grid gap-3 sm:grid-cols-3">
          {MAIL_LIMITS.map((l) => (
            <ConfigField
              key={l.field}
              label={l.label}
              type="number"
              value={m[l.field]}
              onChange={setIMAP(l.field)}
              placeholder={String(l.preset)}
              help={l.help}
            />
          ))}
        </div>
      </ConfigGroup>
    </>
  );
}

/** PasswordChoice is who gives the mailbox its password (#3129): the
 * administrator now, or one named person from their Profile page. */
function PasswordChoice({ form, creating, set }: { form: WebhookForm; creating: boolean; set: Setter }) {
  const byPerson = form.passwordBy === "person";
  const options = [
    { value: "admin", label: "Enter it now" },
    { value: "person", label: "A person sets it" },
  ] as const;
  return (
    <div className="space-y-3">
      <div className="space-y-1.5">
        <span className="text-xs font-medium" id="mailbox-password-by">
          Password
        </span>
        <div role="radiogroup" aria-labelledby="mailbox-password-by" className="inline-flex rounded-md border p-0.5">
          {options.map((o) => (
            <button
              key={o.value}
              type="button"
              role="radio"
              aria-checked={form.passwordBy === o.value}
              onClick={() => set("passwordBy")(o.value)}
              className={`rounded px-3 py-1 text-xs ${form.passwordBy === o.value ? "bg-primary text-primary-foreground" : "text-muted-foreground"}`}
            >
              {o.label}
            </button>
          ))}
        </div>
      </div>
      {byPerson && (
        <ConfigField
          label="Person who sets the password"
          required
          value={form.secretSetter}
          onChange={set("secretSetter")}
          placeholder="lee@example.com"
          help="They see a Mailbox password card on their Profile page. They can set or replace the password, nothing else on this source."
        />
      )}
      {(!byPerson || !creating) && (
        <ConfigField
          label={creating ? "Password" : "New password"}
          required={creating}
          sensitive
          value={form.secret}
          onChange={set("secret")}
          help={creating ? "Never shown again after it is saved." : "Leave empty to keep the stored password."}
        />
      )}
    </div>
  );
}

export function ListField({
  label,
  value,
  onChange,
  placeholder,
  help,
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  placeholder?: string;
  help: string;
}) {
  const id = useId();
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id} className="text-xs">
        {label}
      </Label>
      <Textarea
        id={id}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        spellCheck={false}
        rows={3}
        aria-describedby={`${id}-help`}
        className="font-mono text-xs"
      />
      <p id={`${id}-help`} className="text-xs text-muted-foreground">
        {help}
      </p>
    </div>
  );
}
