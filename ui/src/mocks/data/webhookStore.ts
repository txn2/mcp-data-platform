import type { ListedSource, Outcome, RefusedLine, SourceKind, SourcePage } from "@/api/admin/hooks/webhookList";
import type { WebhookAttachmentRepair, WebhookIMAPFolder, WebhookListener, WebhookReread, WebhookSource } from "@/api/admin/types";

// The webhook sources of the mock portal, with what they received and refused
// (#3490 to #3497, internal/admin/webhooklistapi).

export const MINUTE = 60_000;
const HOUR = 60;
const DAY = 24 * HOUR;
export const ago = (minutes: number) => new Date(Date.now() - minutes * MINUTE).toISOString();

/** Minutes ago, why, what the server noted, how many at once, and their events. */
export type MockRefusal = [number, Outcome, string, number, string[]?];

export interface MockSource {
  source: WebhookSource;
  /** Events a day, for one that receives them all the time. */
  daily: number;
  /** Minutes ago of each event, for one that receives few. */
  times: number[];
  /** Minutes since the last event. null: never. */
  last: number | null;
  refused: MockRefusal[];
  /** Hours whose events could not be packed into a file. */
  unpacked?: { count: number; note: string; minutes: number };
  /** Why its mailbox or database cannot be read. */
  down?: { note: string; minutes: number };
  /** The answer times of the last day: the half, 99 of 100, the slowest. */
  answers?: [number, number, number];
  silent: number | null;
  events: number;
  bytes: number;
  automations: ListedSource["automations"];
  projects: ListedSource["projects"];
  form?: ListedSource["form"];
  folders?: WebhookIMAPFolder[];
  repair?: WebhookAttachmentRepair;
  listener?: WebhookListener;
  reread?: WebhookReread | null;
  waiting: SourcePage["waiting"];
  waitingError?: string;
  remindedAt: string | null;
}

/** The time after which people are told of any source, from Settings. */
export const USUAL_SILENCE = 0;
const SARAH = "sarah.chen@example.com";
const DAVID = "david.park@example.com";
const LISA = "lisa.chang@example.com";
export const STORE = "acme-scratch-resources";

type Given = Partial<Omit<MockSource, "source">> & { name: string; kind?: SourceKind; enabled?: boolean; by?: string; made?: number; changed?: number; auth?: Partial<WebhookSource["auth"]>; config?: WebhookSource["config"] };

const AUTH: Record<SourceKind, Partial<WebhookSource["auth"]>> = {
  http: { mode: "hmac", algorithm: "sha256", signature_header: "X-Signature", encoding: "hex", prefix: "sha256=", signed: "body", tolerance_seconds: 300 },
  imap: { mode: "imap" },
  postgres: { mode: "hmac", secret_set: false },
  form: { mode: "hmac", secret_set: false },
};

export const LIMITS = {
  max_body_bytes: 1_048_576, flush_max_events: 5000, flush_max_interval_ms: 1000, flush_max_bytes: 8_388_608, buffer_limit: 50_000,
  rate_limit_per_minute: 0, rate_limit_burst: 0, raw_retention_days: 1, compact_every_minutes: 60, compacted_retention_days: 400,
};

let versions = 1_766_570_000_000_000;
export const nextVersion = () => String(++versions);
export const tableOf = (name: string) => `webhook_${name.replace(/-/g, "_")}`;

function made({ name, kind = "http", enabled = true, by = SARAH, made: at = 100 * DAY, changed = at, auth, config, ...given }: Given): MockSource {
  const daily = given.daily ?? 0;
  const last = given.last ?? given.times?.[0] ?? null;
  return {
    daily, last, times: [], refused: [], silent: null, automations: [], projects: [], waiting: null, remindedAt: null,
    events: Math.round((daily * at) / DAY) + (given.times?.length ?? 0), bytes: last === null ? 0 : 1_100_000,
    ...given,
    source: {
      name, enabled, connection: STORE, path: kind === "http" ? `/hooks/${name}` : "", table: tableOf(name),
      auth: { secret_set: true, ...AUTH[kind], ...auth } as WebhookSource["auth"],
      config: { ...LIMITS, input: kind, ...config },
      created_by: by, created_at: ago(at), updated_at: ago(changed), version: nextVersion(),
    },
  };
}

const every = (n: number, first: number, step: number) => Array.from({ length: n }, (_, i) => first + i * step);
const NOTE = "opening s3://webhook-archive/supplier-prices/2026-12-22T13/: connect: connection refused";
const DIFFERS = "the signature does not match";
const LONG = "regional-operations-and-store-support-for-all-districts-and-shops".slice(0, 60);

const MAILBOX = {
  host: "imap.example.com", port: 993, tls: "tls" as const, folders: ["INBOX", "INBOX/Suppliers"], allow_senders: ["@supplier.example.com", "billing@example.net"],
  require_auth_pass: true, trusted_authserv_id: "mx.example.com", poll_seconds: 60, max_message_bytes: 10_485_760, max_attachment_bytes: 26_214_400, max_total_bytes: 104_857_600,
};

function mailboxes(): MockSource[] {
  return [
    made({
      name: "invoice-inbox", kind: "imap", times: every(61, 95, 330), silent: 3 * DAY, by: DAVID, made: 200 * DAY, bytes: 2_600_000_000, events: 9_120, automations: [{ id: "au-invoices", name: "File invoices", enabled: true }],
      auth: { username: "invoices@example.com", secret_set_by: DAVID, secret_set_at: ago(200 * DAY) },
      config: { imap: MAILBOX },
      refused: [[2000, "unreadable", "INBOX, message 4711: malformed MIME header: missing colon", 1], [9100, "unreadable", "INBOX/Suppliers, message 88: the message has no end", 1]],
      folders: [
        { folder: "INBOX", uid_validity: 1_730_000_000, last_uid: 9320, stored: 8804, hidden_not_allowed: 412, hidden_unauthenticated: 7, last_polled_at: ago(0.4) },
        { folder: "INBOX/Suppliers", uid_validity: 1_730_000_001, last_uid: 330, stored: 316, hidden_not_allowed: 0, hidden_unauthenticated: 2, last_polled_at: ago(0.4) },
      ],
      repair: { repaired_at: ago(40 * DAY), moved: 12, removed: 3, removed_files: 9, collapsed: 1, collapsed_files: 2, kept: 0, unmoved: 0, failed: 0, report: { moved: [], removed: [], collapsed: [], kept: [] } },
      reread: null,
    }),
    made({
      name: "team-inbox", kind: "imap", enabled: false, by: SARAH, made: 2 * DAY, auth: { username: "inbox@example.com", secret_set: false, secret_setter: LISA },
      config: { imap: { ...MAILBOX, folders: ["INBOX"], trusted_authserv_id: "" } }, folders: [],
    }),
  ];
}

function databases(): MockSource[] {
  return [
    made({
      name: "store-database-orders", kind: "postgres", daily: 315, last: 4, by: DAVID, made: 80 * DAY, bytes: 240_000_000, projects: [{ id: "proj-app", name: "Store app" }],
      config: { postgres: { connection: "store-app", mode: "outbox", table: "shop.outbox", poll_seconds: 10, max_payload_bytes: 65_536 } },
      refused: [[6100, "too_large", "outbox row 21904 is 71820 bytes, more than max_payload_bytes (65536)", 1]],
      listener: { replica: "portal-0", listening_since: ago(3 * DAY), last_event_at: ago(4), delivered: 25_200, rejected: 1 },
      waiting: { rows: 2, more: false, oldest: ago(0.2) },
    }),
    made({
      name: "price-notifications", kind: "postgres", daily: 40, last: 300, by: DAVID, made: 30 * DAY, bytes: 9_000_000,
      config: { postgres: { connection: "store-app", mode: "notify", channels: ["price_changed", "stock_low"], max_payload_bytes: 65_536 } },
      refused: [[4000, "too_large", "a notification on channel price_changed is 70112 bytes, more than max_payload_bytes (65536)", 1]],
      down: { note: "the database did not answer: connection refused", minutes: 42 },
      listener: { replica: "", delivered: 1190, rejected: 1, last_error: "the database did not answer: connection refused", last_error_at: ago(42), last_failure: "the database did not answer: connection refused" },
    }),
  ];
}

function forms(): MockSource[] {
  const form = (title: string, script_id: string, endpoint: string, more: object = {}) => ({ form: { title, script_id, endpoint, ...more }, config: { form: { script_id, endpoint, decrypt_personas: ["admin"] } } });
  return [
    made({ name: "form-holiday-opening-hours", kind: "form", times: every(23, 44, 880), by: SARAH, made: 60 * DAY, projects: [{ id: "proj-hours", name: "Store opening hours" }], automations: [{ id: "au-hours", name: "Holiday opening hours", enabled: true }], ...form("Holiday opening hours", "au-hours", "holiday-hours") }),
    made({ name: "form-store-visit", kind: "form", times: [2900, 5200, 8800, 11_000, 15_000], by: DAVID, made: 150 * DAY, ...form("Store visit report", "au-visits", "store-visit") }),
    made({ name: "form-complaints", kind: "form", by: LISA, made: 12 * DAY, ...form("Complaints", "au-complaints", "complaints", { gone: true }) }),
  ];
}

function posted(): MockSource[] {
  return [
    made({
      name: "supplier-prices", daily: 59, last: 38, made: 260 * DAY, bytes: 88_000_000, answers: [36, 240, 900], automations: [{ id: "au-prices", name: "Supplier price changes", enabled: true }], projects: [{ id: "proj-supplier", name: "Supplier onboarding" }],
      unpacked: { count: 3, note: NOTE, minutes: 170 },
      refused: [[95, "rate_limited", "the source’s rate limit was reached", 41], [1300, "invalid_body", "the body is not JSON: unexpected end of input", 1]],
    }),
    made({
      name: "new-orders", daily: 1303, last: 1, made: 300 * DAY, changed: 3 * DAY, bytes: 1_900_000_000, answers: [38, 310, 1240], projects: [{ id: "proj-spring", name: "Spring sale" }], automations: [{ id: "au-orders", name: "Orders to the warehouse", enabled: true }, { id: "au-thanks", name: "Thank-you emails", enabled: false }],
      auth: { previous_secret_until: ago(-20 * HOUR), signed: "timestamp.body", timestamp_header: "X-Timestamp" },
      config: { ...LIMITS, handshake: "none", split: "$", event_id_path: "id", event_type_path: "type", key_path: "data.customer_id", raw_retention_days: 7, max_body_bytes: 1_048_576 },
      refused: [
        [300, "too_large", "the body is larger than max_body_bytes", 1], [1700, "too_large", "the body is larger than max_body_bytes", 1],
        [2100, "sender_gone", "the sender disconnected after 30s, before its events were written", 1, ["order-100311"]],
        ...every(7, 2890, 1).map((at, i): MockRefusal => [at, "write_failed", "the platform is shutting down", 1, [`order-${99_820 + i}`]]),
        [7700, "sender_gone", "the sender disconnected after 30s, before its events were written", 1, every(6, 99_120, 1).map((i) => `order-${i}`)],
      ],
    }),
    made({ name: "stock-counts", made: 3 * DAY, by: DAVID, refused: every(287, 4, 15).map((at): MockRefusal => [at, "unauthorized", DIFFERS, 1]) }),
    made({ name: "email-events", daily: 402_113, last: 0.1, made: 300 * DAY, bytes: 12_400_000_000, answers: [250, 2500, 24_600], auth: { preset: "" }, config: { split: "$", event_id_path: "sg_event_id", event_type_path: "event", persona: "marketing", compact_every_minutes: 15, raw_retention_days: 7 }, refused: [[190, "buffer_full", "the source's buffer is full", 40], [12, "unauthorized", "the timestamp is outside the tolerance window", 3]] }),
    made({ name: "billing-events", last: 30 * HOUR, times: every(12, 30 * HOUR, DAY), silent: DAY, made: 20 * DAY, auth: { mode: "basic", username: "billing" }, bytes: 3_100_000 }),
    made({ name: "order-updates", daily: 9800, last: 0.6, made: 3 * DAY, answers: [1000, 1000, 1210], auth: { mode: "path_token" }, bytes: 6_400_000, refused: [[30, "invalid_body", "the body is not JSON", 31]] }),
    made({ name: "crm-contacts", enabled: false, last: 50 * HOUR, times: every(9, 50 * HOUR, 400), made: 9 * DAY, changed: 2 * DAY, auth: { mode: "header_token", header: "X-Webhook-Token" }, config: { handshake: "cloudevents", compacted_retention_days: 0, rate_limit_per_minute: 600 } }),
    made({ name: "old-till", enabled: false, last: 60_480, made: 700 * DAY, changed: 42 * DAY, bytes: 410_000_000, events: 700_120, auth: { mode: "body_token", token_path: "token" } }),
    made({ name: LONG, daily: 12, last: 200, made: 900 * DAY, bytes: 91_000_000_000, answers: [2500, 10_000, 30_000], projects: [{ id: "proj-1", name: "Regional operations and store support of the northern districts" }, { id: "proj-2", name: "Winter" }], automations: Array.from({ length: 4 }, (_, i) => ({ id: `au-long-${i}`, name: `Regional operations and store support, part ${i + 1}`, enabled: true })) }),
  ];
}

/** Enough for a second page. */
const many = () => Array.from({ length: 46 }, (_, i) => made({ name: `region-${i + 1}-sales`, daily: 12 + ((i * 7) % 90), last: 1 + ((i * 13) % 50), made: (100 + i) * DAY, bytes: (i + 1) * 3_000_000, answers: [36, 240, 900], refused: i % 6 ? [] : [[(i * 37) % 1300 + 5, "unauthorized", DIFFERS, 1 + (i % 4)]] }));

let sources: MockSource[] = [];
export function resetMockWebhooks(): void {
  sources = [...posted(), ...mailboxes(), ...databases(), ...forms(), ...many()];
}
resetMockWebhooks();

export const mockWebhookStore = (): MockSource[] => sources;
export const findMockWebhook = (name: string): MockSource | undefined => sources.find((s) => s.source.name === name);
export const addMockWebhook = (source: WebhookSource): void => { sources = [{ ...made({ name: source.name }), source }, ...sources]; };
export const removeMockWebhook = (name: string): void => { sources = sources.filter((s) => s.source.name !== name); };

/** The events between two moments, given as minutes ago. A busy one receives more by day than by night. */
export function eventsBetween(s: MockSource, from: number, to: number): number {
  if (!s.source.enabled && s.daily) return 0;
  const few = s.times.filter((m) => m <= from && m > to).length;
  if (!s.daily || s.last === null || from <= s.last) return few;
  const until = Math.max(to, s.last);
  const hour = new Date(Date.now() - ((from + until) / 2) * MINUTE).getHours();
  const share = 1 + 0.7 * Math.sin(((hour - 8) / 24) * 2 * Math.PI) + (((Math.round(from) * 7) % 11) - 5) / 40;
  return few + Math.round((s.daily * (from - until) * share) / DAY);
}

const refusedIn = (s: MockSource, minutes: number) => s.refused.filter(([at]) => at <= minutes);

function mostRefused(s: MockSource): ListedSource["refused_most"] {
  const sums = new Map<Outcome, { outcome: Outcome; reason: string; count: number; at: string }>();
  for (const [at, outcome, reason, count] of refusedIn(s, DAY)) {
    const seen = sums.get(outcome);
    if (seen) seen.count += count;
    else sums.set(outcome, { outcome, reason, count, at: ago(at) });
  }
  return [...sums.values()].sort((a, b) => b.count - a.count)[0] ?? null;
}

const quiet = (s: MockSource) => s.last === null || s.last > DAY;

function problemOf(s: MockSource): ListedSource["problem"] {
  if (!s.source.enabled) return null;
  if (s.down) return { kind: "cannot_read", note: s.down.note, since: ago(s.down.minutes) };
  if (s.unpacked) return { kind: "files_not_made", note: s.unpacked.note, count: s.unpacked.count, since: ago(s.unpacked.minutes) };
  const refused = refusedIn(s, DAY).reduce((n, r) => n + r[3], 0);
  if (quiet(s) && refused > 0) return { kind: "all_refused", note: mostRefused(s)?.reason, count: refused, since: ago(DAY) };
  const after = s.silent ?? USUAL_SILENCE;
  return after > 0 && s.last !== null && s.last > after ? { kind: "silent_too_long", since: ago(s.last - after) } : null;
}

function stateOf(s: MockSource): ListedSource["state"] {
  if (!s.source.enabled) return "off";
  if (s.down || s.unpacked) return "failing";
  return quiet(s) ? "silent" : "receiving";
}

function whatOf({ source: { auth, config }, form }: MockSource): string {
  if (config.imap) return auth.username ?? "";
  if (config.postgres) return `${config.postgres.connection}: ${config.postgres.table ?? (config.postgres.channels ?? []).join(", ")}`;
  return form?.title ?? "";
}

/** A source as the list shows it. */
export function listedWebhook(s: MockSource): ListedSource {
  const { source } = s;
  const accepted = eventsBetween(s, DAY, 0);
  return {
    name: source.name, enabled: source.enabled, state: stateOf(s), problem: problemOf(s), kind: source.config.input ?? "http", what: whatOf(s), connection: source.connection, table: source.table,
    last_event_at: s.last === null ? null : ago(s.last), accepted_24h: accepted, refused_24h: refusedIn(s, DAY).reduce((n, r) => n + r[3], 0), refused_most: mostRefused(s),
    answered_ms: s.answers && accepted ? s.answers[1] : null, silent_after_minutes: s.silent ?? USUAL_SILENCE, silent_own: s.silent !== null,
    events: s.events, bytes: s.bytes, automations: s.automations, projects: s.projects, form: s.form,
    waits_for: source.auth.secret_setter && !source.auth.secret_set ? source.auth.secret_setter : undefined,
    created_by: source.created_by, created_at: source.created_at, updated_at: source.updated_at, version: source.version,
  };
}

const hashOf = (seed: number) => Array.from({ length: 64 }, (_, i) => "0123456789abcdef"[(i * 7 + seed * 13 + ((i * i) % 11)) % 16]).join("");

/** What the sources refused, the newest first. */
export function refusedLines(): RefusedLine[] {
  return sources
    .flatMap((s) => s.refused.map(([at, outcome, reason, count, ids = []], i) => ({ id: `${s.source.name}.${i}`, source: s.source.name, outcome, reason, at: ago(at), first_at: ago(at + (count > 1 ? Math.max(2, count / 20) : 0)), count, request_hash: ids.length ? hashOf(at) : "", event_ids: ids })))
    .sort((a, b) => b.at.localeCompare(a.at));
}
