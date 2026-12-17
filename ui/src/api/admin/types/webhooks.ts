// Inbound webhook sources (#1870), as /api/v1/admin/webhooks/sources returns
// them. A view never carries a secret: `secret_set` says whether one is
// stored, and `previous_secret_until` how long the one before a rotation is
// still accepted.

import type { AlertRecipients } from "../hooks/settings";

export type WebhookAuthMode =
  | "hmac"
  | "header_token"
  | "basic"
  | "path_token"
  | "ed25519"
  | "body_token"
  | "jwt"
  | "imap";

/** WebhookHandshake is the sender setup check a source answers (#2223). */
export type WebhookHandshake =
  | "none"
  | "cloudevents"
  | "challenge_echo"
  | "zoom"
  | "discord"
  | "graph_validation";

/** Fields #2223 added to a source's auth, read and written alike. */
interface WebhookAuthSenderFields {
  /** A sender's whole convention by name; the settings left unset come from it. */
  preset?: string;
  /** The signature header's layout over {signature} and {timestamp}. */
  header_pattern?: string;
  /** Absent for the secret as written, or base64. */
  secret_encoding?: string;
  /** Where in the body the signed timestamp is. */
  timestamp_path?: string;
  /** Where in the body a body_token source's token is. */
  token_path?: string;
}

/** WebhookInput is where a source's events come from: posted to it, read
 * from a mailbox the platform polls, each message one event (#2247), a
 * form's accepted submissions, each one event (#2178), or an application
 * database's notifications or outbox rows (#2408). */
export type WebhookInput = "http" | "imap" | "form" | "postgres";

/** WebhookPostgres is the application database a postgres source reads
 * (#2408): notifications on its channels, or the rows of an outbox table. */
export interface WebhookPostgres {
  connection: string;
  mode: "notify" | "outbox";
  channels?: string[];
  /** The outbox, as schema.table. */
  table?: string;
  poll_seconds?: number;
  max_payload_bytes?: number;
}

/** WebhookListener is a postgres source's listener: the replica listening,
 * what it filed and refused, and its last failure. */
export interface WebhookListener {
  replica: string;
  listening_since?: string;
  last_event_at?: string;
  delivered: number;
  rejected: number;
  last_error?: string;
  last_error_at?: string;
}

/** WebhookFormBinding is the form a form's source collects for (#2178); the
 * platform makes the source when the form is bound to an endpoint. */
export interface WebhookFormBinding {
  script_id: string;
  endpoint: string;
  /** The personas a script may decrypt the form's sensitive fields as. */
  decrypt_personas?: string[];
}

/** WebhookIMAP is the mailbox an imap source polls. The login is the source's
 * auth: mode imap, its username, and its password as the write-only secret. */
export interface WebhookIMAP {
  host: string;
  port?: number;
  tls?: "tls" | "starttls";
  folders: string[];
  /** Addresses and @domain entries whose mail becomes an event; anyone else's is counted and never stored. */
  allow_senders: string[];
  /** Absent is on: an allowed sender's mail is kept only with an aligned SPF, DKIM or DMARC pass. */
  require_auth_pass?: boolean;
  trusted_authserv_id?: string;
  tls_ca_bundle_pem?: string;
  poll_seconds?: number;
  max_message_bytes?: number;
  max_attachment_bytes?: number;
  /** The most read of one message larger than max_message_bytes (#3038). */
  max_total_bytes?: number;
}

/** WebhookIMAPFolder is one folder of an imap source as its polls left it. */
export interface WebhookIMAPFolder {
  folder: string;
  uid_validity: number;
  last_uid: number;
  stored: number;
  hidden_not_allowed: number;
  hidden_unauthenticated: number;
  last_polled_at?: string;
  last_error?: string;
}

/**
 * WebhookAttachmentRepair is what the repair of an imap source's attachments
 * did (#2836, #2842): the whole counts across its passes, and the first 100
 * folders of each list, as paths in the source's library.
 */
export interface WebhookAttachmentRepair {
  repaired_at: string;
  moved: number;
  removed: number;
  removed_files: number;
  /** Copies of a message no event names, under another numbering of its folder (#2842). */
  collapsed: number;
  collapsed_files: number;
  kept: number;
  /** Folders a message names left where they were: its folder already held its files (#2845). Absent before #2845. */
  unmoved?: number;
  /** Folders a move or removal failed on, left where they were (#2845). Absent before #2845. */
  failed?: number;
  report: {
    moved: { from: string; to: string }[];
    removed: { folder: string; files: number }[];
    collapsed: { folder: string; files: number }[];
    kept: string[];
    unmoved?: string[];
    failed?: { folder: string; error: string }[];
  };
}

export interface WebhookAuthView extends WebhookAuthSenderFields {
  mode: WebhookAuthMode;
  secret_set: boolean;
  previous_secret_until?: string;
  algorithm?: string;
  signature_header?: string;
  encoding?: string;
  prefix?: string;
  timestamp_header?: string;
  tolerance_seconds?: number;
  signed?: string;
  id_header?: string;
  header_format?: string;
  header?: string;
  username?: string;
  /** The one person who sets a mailbox source's password from their Profile page (#3129). */
  secret_setter?: string;
  /** Who set the password held now, and when; never the password. */
  secret_set_by?: string;
  secret_set_at?: string;
}

export interface WebhookConfig {
  /** Absent is http. */
  input?: WebhookInput;
  imap?: WebhookIMAP;
  form?: WebhookFormBinding;
  postgres?: WebhookPostgres;
  handshake?: WebhookHandshake;
  /** The body field a challenge_echo check carries; absent is challenge. */
  challenge_field?: string;
  max_body_bytes?: number;
  split?: string;
  event_id_path?: string;
  event_type_path?: string;
  key_path?: string;
  persona?: string;
  /** The length of the window events are partitioned and compacted by. */
  compact_every_minutes?: number;
  flush_max_events?: number;
  flush_max_interval_ms?: number;
  flush_max_bytes?: number;
  buffer_limit?: number;
  rate_limit_per_minute?: number;
  rate_limit_burst?: number;
  raw_retention_days?: number;
  compacted_retention_days?: number;
  /** How search indexes the compacted windows; absent leaves it to resources.index. */
  index?: "full" | "metadata" | "none";
}

export interface WebhookSource {
  name: string;
  enabled: boolean;
  connection: string;
  /** Where the sender posts, relative to the platform's address; empty for an imap or form source. */
  path: string;
  /** What readers query, in the connection's scratch schema. */
  table: string;
  auth: WebhookAuthView;
  config: WebhookConfig;
  created_by?: string;
  created_at: string;
  updated_at: string;
  /** What a create or change answered besides the source, without refusing
   * it (#2132, #2134); absent from a list or a read. */
  warnings?: string[];
}

/** WebhookRejection is a run of refused requests with one outcome and
 * reason: `count` of them, the first at `first_at`, the latest at `at`. */
export interface WebhookRejection {
  at: string;
  first_at: string;
  count: number;
  outcome: string;
  reason: string;
  /** SHA-256 of the refused request's body, when its events were read; empty otherwise. */
  request_hash: string;
  /** Ids of the refused request's first 20 events; empty when they were not read. */
  event_ids: string[];
}

/** WebhookSlowAck is the slowest delivery answered 202 in a span: when, how
 * long the sender waited, and how long its events spent in the buffer,
 * recording their window and writing their segment. */
export interface WebhookSlowAck {
  at: string;
  total_ms: number;
  buffer_ms: number;
  mark_ms: number;
  put_ms: number;
}

/** WebhookAckLatency is how long the deliveries answered 202 waited for that
 * answer. p50_ms and p99_ms are the upper bound of the bucket the percentile
 * falls in, capped at max_ms. */
export interface WebhookAckLatency {
  count: number;
  p50_ms: number;
  p99_ms: number;
  max_ms: number;
  slowest: WebhookSlowAck | null;
}

export interface WebhookStatus {
  last_hour: Record<string, number>;
  last_day: Record<string, number>;
  last_segment_at: string | null;
  last_compacted_window: string | null;
  pending: number;
  failing: number;
  last_error?: string;
  oldest_window: string | null;
  ack_last_hour: WebhookAckLatency;
  ack_last_day: WebhookAckLatency;
  rejections: WebhookRejection[];
  /** Raw files recorded against the open window, and the 95th percentile of
   * that count over the windows of the last day (#2132). */
  segments_open_window: number;
  segments_per_window_p95: number;
}

export interface WebhookSourceDetail {
  source: WebhookSource;
  status: WebhookStatus;
  /** An imap source's folders; absent for an http source. */
  imap?: WebhookIMAPFolder[];
  /** What the one-time repair of an imap source's attachments did (#2836); absent until it ran. */
  attachment_repair?: WebhookAttachmentRepair;
  /** A postgres source's listener; absent for any other source. */
  postgres?: WebhookListener;
  /** A mailbox source's latest re-read of a folder (#3096); null until one is asked for (#3122), absent on any other source. */
  reread?: WebhookReread | null;
}

/** WebhookRereadCounts are what a re-read did with each message it read, by reason (#3096). */
export interface WebhookRereadCounts {
  filed: number;
  already_filed: number;
  not_allowed: number;
  unauthenticated: number;
  unreadable: number;
}

/** WebhookReread is the latest re-read of one folder of a mailbox source (#3096). */
export interface WebhookReread {
  source: string;
  folder: string;
  /** The day read from, YYYY-MM-DD. */
  since: string;
  started_by: string;
  started_at: string;
  state: "waiting" | "running" | "finished" | "failed";
  updated_at: string;
  finished_at?: string;
  read: number;
  counts: WebhookRereadCounts;
  /** The folder held more messages since the day than one re-read reads. */
  limited: boolean;
  /** Why a failed re-read stopped. */
  error?: string;
}

/** WebhookRereadInput is the body of a re-read: a folder the source reads and the day read from. */
export interface WebhookRereadInput {
  folder: string;
  since: string;
}

/** WebhookSourceHealth is one source as GET /webhooks/status?view=sources answers it (#3098). */
export interface WebhookSourceHealth {
  name: string;
  enabled: boolean;
  health: WebhookHealth;
  failing: number;
  last_event_at: string | null;
}

export interface WebhookAuthInput extends WebhookAuthSenderFields {
  /** Empty for a form's source, which takes no auth. */
  mode: WebhookAuthMode | "";
  /** Write-only. Empty on an update keeps the stored secret. */
  secret?: string;
  algorithm?: string;
  signature_header?: string;
  encoding?: string;
  prefix?: string;
  timestamp_header?: string;
  tolerance_seconds?: number;
  signed?: string;
  id_header?: string;
  header_format?: string;
  header?: string;
  username?: string;
  /** Names the person who sets a mailbox source's password in place of secret (#3129). */
  secret_setter?: string;
}

export interface WebhookSourceInput {
  name?: string;
  enabled?: boolean;
  connection?: string;
  auth: WebhookAuthInput;
  config: WebhookConfig;
  rotation_overlap_seconds?: number;
}

// The status of every source in one response (#1979), as
// /api/v1/admin/webhooks/status returns it.

/** WebhookHealth is a source's overall state. When more than one applies,
 * the first of disabled, failing, silent, receiving is reported. */
export type WebhookHealth = "receiving" | "silent" | "failing" | "disabled";

/** WebhookStatusRange is the span the series covers; custom takes a from and a to. */
export type WebhookStatusRange = "hour" | "day" | "week" | "custom";

/** WebhookCustomSpan is a custom range's bounds, RFC 3339. */
export interface WebhookCustomSpan {
  from: string;
  to: string;
}

export interface WebhookSourceStatus {
  name: string;
  enabled: boolean;
  health: WebhookHealth;
  auth_mode: WebhookAuthMode;
  /** What feeds the source (#2792): posted to, a mailbox, a form, a database. */
  input: "http" | "imap" | "form" | "postgres";
  connection: string;
  table: string;
  /** When the source last received an event; null when it never has. */
  last_event_at: string | null;
  last_hour: Record<string, number>;
  last_day: Record<string, number>;
  pending: number;
  failing: number;
  last_error?: string;
  ack_last_hour: WebhookAckLatency;
  ack_last_day: WebhookAckLatency;
  /** Raw files recorded against the open window, and the 95th percentile of
   * that count over the windows of the last day (#2132). */
  segments_open_window: number;
  segments_per_window_p95: number;
}

/** WebhookVolumePoint is one source's requests with one outcome in the
 * bucket starting at `at`. A bucket with no requests has no point. */
export interface WebhookVolumePoint {
  at: string;
  source: string;
  outcome: string;
  count: number;
}

export interface WebhookSourceRejection extends WebhookRejection {
  source: string;
}

export interface WebhookStatusOverview {
  generated_at: string;
  range: WebhookStatusRange;
  /** The series' lower bound: a minute is counted when it is at or after it. */
  from: string;
  /** Its upper bound, exclusive. */
  until: string;
  bucket_seconds: number;
  silent_after_seconds: number;
  sources: WebhookSourceStatus[];
  volume: WebhookVolumePoint[];
  rejections: WebhookSourceRejection[];
  /** Every receiver's local spool, by replica; empty where none spools (#2121). */
  spools: WebhookReplicaSpool[];
  /** The history over the range (#2150). */
  history: WebhookHistory;
}

/** WebhookStatusPoint counts one source's requests answered with one HTTP
 * status in one bucket; status 0 is a sender that left before its answer. */
export interface WebhookStatusPoint {
  at: string;
  source: string;
  http_status: number;
  count: number;
}

/** WebhookReplicaMinute is one receiver's bucket: events received and written
 * to object storage, and its spool's depth and oldest age. */
export interface WebhookReplicaMinute {
  at: string;
  replica: string;
  received_events: number;
  drained_events: number;
  drained_bytes: number;
  spool_bytes: number;
  spool_events: number;
  oldest_age_seconds: number;
}

/** WebhookAckPoint is one source's acknowledgement latency in one bucket,
 * with each stage's average; with a spool, put is the spool's sync. */
export interface WebhookAckPoint {
  at: string;
  source: string;
  count: number;
  p50_ms: number;
  p99_ms: number;
  max_ms: number;
  buffer_ms: number;
  mark_ms: number;
  put_ms: number;
}

/** WebhookCompactionRun is one compaction of one window. */
export interface WebhookCompactionRun {
  source: string;
  window_start: string;
  at: string;
  duration_ms: number;
  lag_seconds: number;
  segments: number;
  events: number;
  input_bytes: number;
  decoded_bytes: number;
  output_bytes: number;
}

export interface WebhookSourceStorage {
  source: string;
  raw_bytes: number;
  raw_segments: number;
  compacted_bytes: number;
  compacted_windows: number;
}

export interface WebhookHistory {
  statuses: WebhookStatusPoint[];
  replicas: WebhookReplicaMinute[];
  ack: WebhookAckPoint[];
  /** ack_edges_ms are the acknowledgement buckets' upper bounds, which a
   * point's p50 and p99 are estimated between (#2651). */
  ack_edges_ms: number[];
  compactions: WebhookCompactionRun[];
  storage: WebhookSourceStorage[];
  sizing: {
    memory_limit_bytes: number;
    largest: {
      source: string;
      window_start: string;
      decoded_bytes: number;
      input_bytes: number;
      events: number;
      percent_of_limit: number;
    } | null;
    warn_at_percent: number;
    warning: boolean;
  };
}

/** WebhookThresholds are a warning and a critical value; 0 is off. */
export interface WebhookThresholds {
  warning: number;
  critical: number;
}

/** WebhookSourceRules are the per-source conditions; an absent rule takes the default. */
export interface WebhookSourceRules {
  refusal_minutes?: number;
  unauthorized_percent?: WebhookThresholds;
  ack_p99_ms?: WebhookThresholds;
  compaction_overdue_minutes?: WebhookThresholds;
  silent_after_minutes?: number;
}

/** WebhookAlertSettings are the webhook receiver's alerts (#2149). */
export interface WebhookAlertSettings {
  /** Who the alerts tell (#2909). */
  recipients: AlertRecipients;
  spool_fill_percent: WebhookThresholds;
  spool_age_percent: WebhookThresholds;
  drain_failures: WebhookThresholds;
  drain_failing_minutes: number;
  not_reporting_seconds: number;
  spool_volume_free_percent: WebhookThresholds;
  defaults: WebhookSourceRules;
  sources: Record<string, WebhookSourceRules>;
  updated_by?: string;
  updated_at?: string;
}

export type WebhookAlertInput = Partial<Omit<WebhookAlertSettings, "updated_by" | "updated_at">>;

/** One receiver's local spool as it last reported it (#2121). */
export interface WebhookReplicaSpool {
  replica: string;
  dir: string;
  bytes: number;
  events: number;
  files: number;
  /** When the oldest event waiting was received; null when the spool is empty. */
  oldest_at: string | null;
  max_bytes: number;
  max_age_seconds: number;
  drained_events: number;
  drain_failures: number;
  last_drain_at: string | null;
  last_error: string;
  started_at: string;
  updated_at: string;
  /** False for a receiver that has not reported for two minutes. */
  reporting: boolean;
}
