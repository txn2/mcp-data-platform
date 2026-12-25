import type { MailboxInput } from "@/api/admin/hooks/webhookEditor";
import type { WebhookIMAP } from "@/api/admin/types";
import { sameValue } from "@/lib/detail";
import { wrongMailHost } from "./checks";
import { configOf, GMAIL, serverMoved, waitsForPerson, type Draft } from "./draft";

export type MailService = "gmail" | "microsoft" | "other";

export const serviceOf = ({ config: { imap } }: Draft): MailService => ((imap?.host ?? "").trim().toLowerCase() === GMAIL.host ? "gmail" : "other");

const PORTS = { tls: 993, starttls: 143 };

/** The port that belongs to the encryption, unless somebody entered another one. */
export function portFor(tls: "tls" | "starttls", port: number | null | undefined): number | null | undefined {
  const usual = port === undefined || port === PORTS.tls || port === PORTS.starttls;
  return usual ? PORTS[tls] : port;
}

/** The mail server and its name belong together. */
export const chooseService = (start: Draft, service: MailService): Partial<WebhookIMAP> => {
  if (service === "gmail") return { host: GMAIL.host, port: undefined, tls: undefined, trusted_authserv_id: GMAIL.signs, tls_ca_bundle_pem: undefined };
  const was = start.config.imap;
  return was && serviceOf(start) === "other" ? { host: was.host ?? "", port: was.port ?? undefined, tls: was.tls ?? undefined, trusted_authserv_id: was.trusted_authserv_id ?? "", tls_ca_bundle_pem: was.tls_ca_bundle_pem ?? undefined } : { host: "", port: undefined, tls: undefined, trusted_authserv_id: "" };
};

/** What a sign-in needs, and nothing else of the source. */
export function lookInput(saved: string | undefined, draft: Draft): MailboxInput {
  const imap = configOf(draft).imap ?? { host: "", folders: [], allow_senders: [] };
  return {
    ...(saved && draft.secret === null ? { source: saved } : {}),
    username: draft.auth.username ?? "",
    ...(draft.secret ? { password: draft.secret } : {}),
    imap: { host: imap.host, port: imap.port, tls: imap.tls, tls_ca_bundle_pem: imap.tls_ca_bundle_pem, folders: [], allow_senders: [] },
  };
}

/** An answer holds only for the server, user and password it was given for. */
export const sameSignIn = (a: MailboxInput | null, b: MailboxInput): boolean => a !== null && sameValue(a, b);

/** The password that is needed for a sign-in is not there. */
const noPassword = (start: Draft, { secret, ...draft }: Draft): boolean => secret === "" || (secret === null && serverMoved(start, { secret, ...draft }));

/** Why the portal cannot sign in yet, or "". */
export function whyNoLook(start: Draft, draft: Draft, person: string): string {
  if (waitsForPerson(start, draft)) return `Not possible before ${person || "the other person"} has entered the password.`;
  const missing = [
    wrongMailHost(draft.config.imap?.host ?? "") && "mail server",
    draft.auth.username?.trim() ? "" : "user",
    noPassword(start, draft) && "password",
  ].filter(Boolean);
  return missing.length ? `Still needed: ${missing.join(", ")}.` : "";
}
