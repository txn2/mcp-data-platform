import { sameValue } from "@/lib/detail";
import { DURATION, SIZE, sayQuantity } from "@/lib/quantity";
import { plural, sayCount } from "@/lib/values";
import { isSender, SENDERS, TESTS } from "../senders";
import { senderOf, USUAL, USUAL_DATABASE, USUAL_MAILBOX, type Draft } from "./draft";

// The settings of a source by the names that the editor gives them: for what
// is changed, what is lost on leaving, and what somebody else saved first.

interface Named {
  label: string;
  of: (draft: Draft) => unknown;
  /** The value in words. Text as it is where it is left out. */
  say?: (value: unknown) => string;
}

const time = (unit = 1) => (v: unknown) => sayQuantity(Number(v) * unit, DURATION);
const size = (v: unknown) => sayQuantity(Number(v), SIZE);
const count = (v: unknown) => sayCount(Number(v));
const onOff = (v: unknown) => (v ? "On" : "Off");
const lines = (v: unknown) => (Array.isArray(v) ? v.join(", ") : "");

const HOW: Record<string, string> = {
  hmac: "A signature in a header", ed25519: "A signature with a key pair (Ed25519)", header_token: "The secret in a header", body_token: "The secret in the body", basic: "A user and a password", jwt: "A signed token (JWT)", path_token: "The secret in the address",
};

const signature = ({ auth: a }: Draft) => [a.signature_header, a.header_format, a.prefix, a.header_pattern, a.algorithm, a.encoding, a.secret_encoding, a.signed, a.id_header, a.timestamp_header, a.timestamp_path, a.tolerance_seconds];
const imap = (d: Draft) => d.config.imap;
const db = (d: Draft) => d.config.postgres;

const NAMED: Named[] = [
  { label: "Sender", of: senderOf, say: (v) => (isSender(String(v)) ? SENDERS[String(v)]!.name : "Another sender") },
  { label: "How it proves itself", of: (d) => (senderOf(d) === "hand" ? d.auth.mode : ""), say: (v) => HOW[String(v)] ?? "As the sender does" },
  { label: "User", of: (d) => d.auth.username },
  { label: "Header", of: (d) => d.auth.header },
  { label: "Field with the secret", of: (d) => d.auth.token_path },
  { label: "Signature", of: signature, say: () => "Other settings" },
  { label: "Test of the address", of: (d) => d.config.handshake, say: (v) => TESTS[(v || "none") as keyof typeof TESTS]?.choice ?? "" },
  { label: "Mail server", of: (d) => [imap(d)?.host, imap(d)?.port, imap(d)?.tls], say: (v) => String((v as unknown[])[0] ?? "") },
  { label: "Certificate authority", of: (d) => imap(d)?.tls_ca_bundle_pem, say: () => "Another certificate" },
  { label: "Who enters the password", of: (d) => d.auth.secret_setter, say: (v) => String(v || "An administrator") },
  { label: "Password", of: (d) => (d.secret === null ? "" : d.secret), say: () => "Another one, not shown" },
  { label: "Folders", of: (d) => imap(d)?.folders, say: lines },
  { label: "Allowed senders", of: (d) => imap(d)?.allow_senders, say: lines },
  { label: "Leave out mail with a forged sender", of: (d) => imap(d)?.require_auth_pass ?? true, say: onOff },
  { label: "Name of the mail server", of: (d) => imap(d)?.trusted_authserv_id },
  { label: "Look for new mail every", of: (d) => imap(d)?.poll_seconds ?? USUAL_MAILBOX.poll_seconds, say: time() },
  { label: "Most text of one message", of: (d) => imap(d)?.max_message_bytes ?? USUAL_MAILBOX.max_message_bytes, say: size },
  { label: "Largest attachment", of: (d) => imap(d)?.max_attachment_bytes ?? USUAL_MAILBOX.max_attachment_bytes, say: size },
  { label: "Most of one message in all", of: (d) => imap(d)?.max_total_bytes ?? USUAL_MAILBOX.max_total_bytes, say: size },
  { label: "Database", of: (d) => db(d)?.connection },
  { label: "How the events get here", of: (d) => db(d)?.mode, say: (v) => (v === "notify" ? "From notifications" : "From a table") },
  { label: "Table", of: (d) => db(d)?.table },
  { label: "Channels", of: (d) => db(d)?.channels, say: lines },
  { label: "Also look into the table every", of: (d) => db(d)?.poll_seconds ?? USUAL_DATABASE.poll_seconds, say: time() },
  { label: "Largest event", of: (d) => db(d)?.max_payload_bytes ?? USUAL_DATABASE.max_payload_bytes, say: size },
  { label: "Where the list is", of: (d) => d.config.split },
  { label: "ID of the event", of: (d) => d.config.event_id_path },
  { label: "Kind of event", of: (d) => d.config.event_type_path },
  { label: "What it is about", of: (d) => d.config.key_path },
  { label: "Persona", of: (d) => d.config.persona },
  { label: "Make a file of the events", of: (d) => d.config.compact_every_minutes ?? USUAL.compact_every_minutes, say: (v) => `Every ${time(60)(v)}` },
  { label: "Keep the events", of: (d) => d.config.compacted_retention_days ?? USUAL.compacted_retention_days, say: (v) => (v ? plural(Number(v), "day") : "For ever") },
  { label: "Keep the events as they arrived", of: (d) => d.config.raw_retention_days ?? USUAL.raw_retention_days, say: (v) => plural(Number(v), "day") },
  { label: "Search finds the files by", of: (d) => d.config.index, say: (v) => ({ full: "Their content and their details", metadata: "Their details only", none: "Nothing" })[String(v)] ?? "What is set for the whole portal" },
  { label: "Largest request", of: (d) => d.config.max_body_bytes ?? USUAL.max_body_bytes, say: size },
  { label: "Requests in a minute", of: (d) => d.config.rate_limit_per_minute || 0, say: (v) => (v ? count(v) : "No limit") },
  { label: "More at once", of: (d) => d.config.rate_limit_burst || 0, say: (v) => (v ? count(v) : "Not set") },
  { label: "Events that may wait", of: (d) => d.config.buffer_limit ?? USUAL.buffer_limit, say: count },
  { label: "Save the waiting events every", of: (d) => d.config.flush_max_interval_ms ?? USUAL.flush_max_interval_ms, say: time(0.001) },
  { label: "Or as soon as this many wait", of: (d) => d.config.flush_max_events ?? USUAL.flush_max_events, say: count },
  { label: "Take events", of: (d) => d.enabled, say: onOff },
];

const plain = (value: unknown) => (value === undefined || value === null ? "" : value);
const differing = (was: Draft, now: Draft) => NAMED.filter(({ of }) => !sameValue(plain(of(was)), plain(of(now))));

/** The names of the settings that differ. What a sender calls its secret is not one of them. */
export function changedLabels(was: Draft, now: Draft, secret = "Password"): string[] {
  return differing(was, now).map(({ label }) => (label === "Password" ? secret : label));
}

/** What somebody else saved, beside what the form started with. */
export const theirChanges = (was: Draft, theirs: Draft) => differing(was, theirs).map(({ label, of, say }) => {
  const value = of(theirs);
  return { label, theirs: (say ? say(value) : String(plain(value))) || "Nothing" };
});
