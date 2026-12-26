import type { SourceKind } from "@/api/admin/hooks/webhookList";
import type { WebhookAuthInput, WebhookAuthMode, WebhookConfig, WebhookIMAP, WebhookPostgres, WebhookSource, WebhookSourceInput } from "@/api/admin/types";
import { sameValue } from "@/lib/detail";

// What the editor of a webhook source holds: the settings under the names that
// the server saves them by, so one the editor does not know stays as it is.

/** Null while a field is empty or holds something that is no number. */
type Held<T> = { [K in keyof T]?: T[K] | null };

export type DraftAuth = Held<Omit<WebhookAuthInput, "mode" | "secret">> & { mode: WebhookAuthInput["mode"] };
export type DraftMailbox = Held<WebhookIMAP>;
export type DraftDatabase = Held<WebhookPostgres>;
export type DraftConfig = Held<Omit<WebhookConfig, "imap" | "postgres">> & { imap?: DraftMailbox; postgres?: DraftDatabase };

export interface Draft {
  name: string;
  connection: string;
  enabled: boolean;
  auth: DraftAuth;
  config: DraftConfig;
  /** Null while the stored one stays. */
  secret: string | null;
  /** For how many seconds a replaced secret is still taken. */
  overlap: number | null;
}

/** What the server uses where nothing is set (internal/webhook/whsource). */
export const USUAL = {
  compact_every_minutes: 60, compacted_retention_days: 400, raw_retention_days: 1,
  max_body_bytes: 1_048_576, buffer_limit: 50_000, flush_max_interval_ms: 1000, flush_max_events: 5000,
  tolerance_seconds: 300,
};
export const USUAL_MAILBOX = { port: 993, tls: "tls" as const, poll_seconds: 60, max_message_bytes: 10 << 20, max_attachment_bytes: 25 << 20, max_total_bytes: 100 << 20 };
export const USUAL_DATABASE = { poll_seconds: 30, max_payload_bytes: 64 << 10 };
export const DAY = 86_400;

export const GMAIL = { host: "imap.gmail.com", signs: "mx.google.com" };

const STARTS: Record<Exclude<SourceKind, "form">, Pick<Draft, "auth" | "config">> = {
  http: { auth: { mode: "" }, config: { input: "http" } },
  imap: { auth: { mode: "imap" }, config: { input: "imap", imap: { host: GMAIL.host, trusted_authserv_id: GMAIL.signs, folders: ["INBOX"], allow_senders: [] } } },
  postgres: { auth: { mode: "" }, config: { input: "postgres", postgres: { mode: "outbox", connection: "" } } },
};

export const newDraft = (kind: Exclude<SourceKind, "form">, name: string, connection: string): Draft => ({ name, connection, enabled: true, secret: "", overlap: DAY, ...STARTS[kind] });

/** A saved source as the editor starts with it. A stored secret is not known here. */
export function draftOf(source: WebhookSource): Draft {
  const { secret_set: stored, previous_secret_until: _until, secret_set_by: _by, secret_set_at: _at, ...auth } = source.auth;
  return { name: source.name, connection: source.connection, enabled: source.enabled, auth, config: source.config as DraftConfig, secret: stored ? null : "", overlap: DAY };
}

export const kindOf = ({ config }: Pick<Draft, "config">): SourceKind => config.input ?? "http";

/** "hand" for a sender that the portal does not know, "" while none is chosen. */
export const senderOf = ({ auth }: Pick<Draft, "auth">): string => auth.preset || (auth.mode ? "hand" : "");
export const byHand = (draft: Draft): boolean => senderOf(draft) === "hand";
export const signs = (mode: string): boolean => mode === "hmac" || mode === "ed25519";
/** The secret is the last part of the address. */
export const inAddress = (draft: Draft): boolean => byHand(draft) && draft.auth.mode === "path_token";
/** Another person enters the password of the mailbox. */
export const byPerson = ({ auth }: Draft): boolean => typeof auth.secret_setter === "string";

const SIGNATURE = ["signature_header", "encoding", "signed", "timestamp_header", "timestamp_path", "id_header", "tolerance_seconds"] as const;
type AuthKey = keyof DraftAuth;
const USED: Record<WebhookAuthMode, readonly AuthKey[]> = {
  hmac: [...SIGNATURE, "algorithm", "prefix", "header_format", "header_pattern", "secret_encoding"],
  ed25519: SIGNATURE,
  header_token: ["header"],
  jwt: ["header"],
  body_token: ["token_path"],
  basic: ["username"],
  path_token: [],
  imap: ["username", "secret_setter"],
};

const hasValue = (value: unknown) => value !== undefined && value !== null && value !== "";
const filled = <T extends object>(held: T): T => Object.fromEntries(Object.entries(held).filter(([, v]) => hasValue(v))) as T;

/** How it proves itself: only the settings that the chosen way reads. */
export function authOf({ auth, config }: Pick<Draft, "auth" | "config">): WebhookAuthInput {
  const { mode, ...rest } = auth;
  // A database and a form have no sender that has to prove itself.
  if (config.input === "postgres" || config.input === "form") return { mode: "" } as WebhookAuthInput;
  // The server knows how each of the known senders proves itself.
  if (auth.preset || mode === "") return { mode, ...filled(rest) } as WebhookAuthInput;
  const used = USED[mode];
  return { mode, ...filled(Object.fromEntries(Object.entries(rest).filter(([k]) => used.includes(k as AuthKey)))) };
}

export function configOf({ config }: Pick<Draft, "config">): WebhookConfig {
  const { imap, postgres, ...rest } = config;
  return { ...filled(rest), ...(imap ? { imap: filled(imap) } : {}), ...(postgres ? { postgres: filled(postgres) } : {}) } as WebhookConfig;
}

export function bodyOf(draft: Draft, isNew: boolean): WebhookSourceInput {
  const replaced = !isNew && Boolean(draft.secret) && kindOf(draft) === "http";
  return {
    ...(isNew ? { name: draft.name, connection: draft.connection } : {}),
    enabled: draft.enabled,
    auth: { ...authOf(draft), ...(draft.secret ? { secret: draft.secret } : {}) },
    config: configOf(draft),
    ...(replaced ? { rotation_overlap_seconds: draft.overlap ?? 0 } : {}),
  };
}

/** Whether the mail server is another one than the stored password was entered for. */
export function serverMoved(was: Draft, now: Draft): boolean {
  const place = ({ config: { imap }, auth }: Draft) => [(imap?.host ?? "").trim().toLowerCase(), imap?.port ?? (imap?.tls === "starttls" ? 143 : 993), (auth.username ?? "").trim()];
  return !sameValue(place(was), place(now));
}

/** Nobody can sign in to the mailbox before another person has entered its password. */
export const waitsForPerson = (was: Draft, now: Draft): boolean => kindOf(now) === "imap" && byPerson(now) && (now.secret !== null || serverMoved(was, now));
