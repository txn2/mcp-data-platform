import type { WebhookIMAP } from "@/api/admin/types";

// The mailbox half of the webhook form (#2247): an imap source polls a
// mailbox, and each message from an allowed sender becomes one event. Held as
// text like the rest of the form; lists are one entry per line.

export interface IMAPForm {
  host: string;
  port: string;
  tls: "tls" | "starttls";
  folders: string;
  allowSenders: string;
  requireAuthPass: boolean;
  trustedAuthServID: string;
  caBundle: string;
  pollSeconds: string;
  maxMessageBytes: string;
  maxAttachmentBytes: string;
  maxTotalBytes: string;
}

/** MAIL_LIMITS are the limits on one message (#3038), with the words the form
 * and the source's page both show them in, and the value an empty one has. */
export const MAIL_LIMITS = [
  {
    field: "maxMessageBytes",
    key: "max_message_bytes",
    label: "Largest message read whole (bytes)",
    preset: 10485760,
    help: "A larger message is read part by part: its text, then each attachment. This is also the most text kept.",
  },
  {
    field: "maxAttachmentBytes",
    key: "max_attachment_bytes",
    label: "Largest attachment (bytes)",
    preset: 26214400,
    help: "A larger attachment is listed with its name and size, and not saved.",
  },
  {
    field: "maxTotalBytes",
    key: "max_total_bytes",
    label: "Most read from one message (bytes)",
    preset: 104857600,
    help: "Once a message reaches this, the attachments left are listed and not saved.",
  },
] as const;

export const EMPTY_IMAP: IMAPForm = {
  host: "",
  port: "",
  tls: "tls",
  folders: "INBOX",
  allowSenders: "",
  requireAuthPass: true,
  trustedAuthServID: "",
  caBundle: "",
  pollSeconds: "",
  maxMessageBytes: "",
  maxAttachmentBytes: "",
  maxTotalBytes: "",
};

const text = (n: number | undefined): string => (n === undefined || n === null ? "" : String(n));

/** lines splits a one-entry-per-line field, dropping blank lines. */
export function lines(v: string): string[] {
  return v
    .split("\n")
    .map((l) => l.trim())
    .filter((l) => l !== "");
}

function num(v: string): number | undefined {
  const t = v.trim();
  if (t === "") return undefined;
  const n = Number(t);
  return Number.isFinite(n) ? n : undefined;
}

/** fromIMAP fills the mailbox fields from a stored source. */
export function fromIMAP(m: WebhookIMAP | undefined): IMAPForm {
  if (!m) return EMPTY_IMAP;
  return {
    host: m.host,
    port: text(m.port),
    tls: m.tls ?? "tls",
    folders: (m.folders ?? []).join("\n"),
    allowSenders: (m.allow_senders ?? []).join("\n"),
    requireAuthPass: m.require_auth_pass ?? true,
    trustedAuthServID: m.trusted_authserv_id ?? "",
    caBundle: m.tls_ca_bundle_pem ?? "",
    pollSeconds: text(m.poll_seconds),
    maxMessageBytes: text(m.max_message_bytes),
    maxAttachmentBytes: text(m.max_attachment_bytes),
    maxTotalBytes: text(m.max_total_bytes),
  };
}

/** imapOf renders the mailbox fields as the source's config.imap. */
export function imapOf(f: IMAPForm): WebhookIMAP {
  const trimmed = f.trustedAuthServID.trim();
  return {
    host: f.host.trim(),
    port: num(f.port),
    tls: f.tls,
    folders: lines(f.folders),
    allow_senders: lines(f.allowSenders),
    require_auth_pass: f.requireAuthPass,
    trusted_authserv_id: trimmed === "" ? undefined : trimmed,
    tls_ca_bundle_pem: f.caBundle.trim() === "" ? undefined : f.caBundle,
    poll_seconds: num(f.pollSeconds),
    max_message_bytes: num(f.maxMessageBytes),
    max_attachment_bytes: num(f.maxAttachmentBytes),
    max_total_bytes: num(f.maxTotalBytes),
  };
}

/** imapProblems are the mailbox settings worth naming before a round trip. */
export function imapProblems(f: IMAPForm, username: string): string[] {
  const out: string[] = [];
  if (f.host.trim() === "") out.push("Enter the mail server's host.");
  if (username.trim() === "") out.push("Enter the mailbox's username.");
  if (lines(f.folders).length === 0) out.push("Name at least one folder to read.");
  if (lines(f.allowSenders).length === 0) {
    out.push("Name the addresses or @domains whose mail becomes events.");
  }
  if (f.requireAuthPass && f.trustedAuthServID.trim() === "") {
    out.push("Enter the receiving server's id, or stop requiring an authenticated sender.");
  }
  return out;
}
