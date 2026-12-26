import type { MailFailure } from "@/api/admin/hooks/mailServer";
import { ApiError } from "@/api/admin/client";
import type { Risk } from "@/lib/settings";
import { plural } from "@/lib/values";
import type { SectionPlan } from "../section/meet";
import { some } from "../section/say";

// The mail server's settings as a form, and what to do about each way a
// message is not taken (#3504).

export type Protection = "starttls" | "implicit" | "none";

export const PROTECTION = [
  { value: "starttls", label: "STARTTLS", help: "Most providers use STARTTLS. Usually port 587." },
  { value: "implicit", label: "TLS", help: "Encrypted from the start of the connection. Usually port 465." },
  { value: "none", label: "None", help: "Not encrypted. The password and all messages can be read in transit. Usually port 25." },
] as const satisfies readonly { value: Protection; label: string; help: string }[];

export const PORTS: Record<Protection, number> = { starttls: 587, implicit: 465, none: 25 };

interface MailSettings {
  enabled?: boolean;
  host?: string;
  port?: number;
  username?: string;
  password_set?: boolean;
  from?: string;
  from_name?: string;
  tls_mode?: string;
}

export interface MailForm {
  enabled: boolean;
  host: string;
  tls_mode: Protection;
  port: number | null;
  username: string;
  /** Null while the stored one stays. */
  password: string | null;
  from: string;
  from_name: string;
  /** One is stored. It is never read back. */
  stored: boolean;
}

export interface MailFacts {
  sent: number;
  last_sent_at?: string;
  not_sent: number;
  last_not_sent_at?: string;
  not_sent_in_a_row: number;
  failure?: MailFailure;
  reason?: string;
  waiting: number;
  attempts: number;
  kept_days: number;
  password_changed_at?: string;
  password_changed_by?: string;
}

export const WAITS = "Waiting emails are deleted after 7 days.";

function risksOf(was: MailForm, now: MailForm): Risk[] {
  if (!now.enabled) return was.enabled ? [{ title: "Turn off email?", text: `Invitations, alerts and reports are not sent by email until you turn this on again. ${WAITS}`, act: "Turn off" }] : [];
  if (now.tls_mode !== "none" || was.tls_mode === "none") return [];
  return [{ title: "Send without encryption?", text: "Anyone between this platform and the mail server can read the password and every message.", act: "Save anyway" }];
}

const isProtection = (v: string | undefined): v is Protection => PROTECTION.some((p) => p.value === v);

export const MAIL_PLAN: SectionPlan<MailSettings, MailForm, MailFacts> = {
  id: "email",
  path: "/settings/smtp",
  fields: [
    { id: "enabled", label: "Send email", noUsual: true },
    { id: "host", label: "Server", noUsual: true },
    { id: "tls_mode", label: "Encryption", say: (v: Protection) => PROTECTION.find((p) => p.value === v)!.label },
    { id: "port", label: "Port", say: (n: number | null) => (n === null ? "empty" : String(n)) },
    { id: "username", label: "Username", noUsual: true },
    { id: "password", label: "Password", secret: true },
    { id: "from", label: "Sender address", noUsual: true },
    { id: "from_name", label: "Sender name", noUsual: true },
  ],
  read: (s) => {
    const mode = isProtection(s.tls_mode) ? s.tls_mode : "starttls";
    return {
      enabled: Boolean(s.enabled),
      host: s.host ?? "",
      tls_mode: mode,
      port: some(s.port) ?? PORTS[mode],
      username: s.username ?? "",
      password: null,
      from: s.from ?? "",
      from_name: s.from_name ?? "",
      stored: Boolean(s.password_set),
    };
  },
  // An empty password keeps the stored one.
  write: ({ stored: _stored, password, ...f }) => ({ ...f, host: f.host.trim(), password: password ?? "" }),
  risks: risksOf,
};

/** A pasted address is more than the name of a server: "smtp://mail.example.com:465/". */
export function readHost(text: string): { host: string; port?: number } {
  const bare = text.trim().toLowerCase().replace(/^[a-z]+:\/\//, "").replace(/\/.*$/, "");
  const [, host, port] = /^(.+):(\d{1,5})$/.exec(bare) ?? [];
  return host ? { host, port: Number(port) } : { host: bare };
}

export const hostProblem = (v: string) => (/^[a-z0-9.-]+$/i.test(v.trim()) ? "" : "Use only letters, numbers, dots and hyphens, such as mail.example.com.");

export const portProblem = (port: number, mode: Protection) => (port === PORTS.implicit && mode !== "implicit" ? "Port 465 requires TLS. Set Encryption to TLS, or use port 587." : "");

const WHAT_TO_DO: Record<MailFailure, string> = {
  unreachable: "Check the server and port, and that this platform can reach them.",
  sign_in: "Check the username, and enter the password again.",
  sender: "Use an address that belongs to this account, or allow this address on the mail server.",
  recipient: "Check the address, or try another recipient.",
  encryption: "Choose the other type of encryption, with its usual port.",
  too_long: "Try again. If it still takes too long, contact the administrator of the mail server.",
  other: "Contact the administrator of the mail server. The server’s response is in the platform log.",
};

export const whatToDo = (kind: string | undefined): string => WHAT_TO_DO[kind as MailFailure] ?? WHAT_TO_DO.other;

/** Why a test was not sent, and what to do about it. */
export function sayMailFailure(err: Error): { why: string; act: string } {
  const kind = err instanceof ApiError ? (err.body as { failure?: string } | undefined)?.failure : undefined;
  return { why: err.message, act: kind === undefined ? "" : whatToDo(kind) };
}

export const sayInARow = (n: number) => (n === 1 ? "The last email could not be sent" : `The last ${plural(n, "email")} could not be sent`);
