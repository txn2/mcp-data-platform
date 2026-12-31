import { dns, setDomainAddresses } from "../handlers/siteDNS";
import { mockMapPresets, mockMapRegions } from "./maps";
import { daysAgo, hoursAgo, mockSays, mockSection, unset, type Values } from "./settingsStore";

// The sections of Settings that are saved as a whole (#3503 to #3517, #3520,
// #3524 to #3528). Those that are lists are in settingsLists.

const MIB = 2 ** 20;
const GIB = 2 ** 30;
const SARAH = "sarah.chen@example.com";
const LISA = "lisa.chang@example.com";
const nobody = { people: [], personas: [], channels: [] };
const level = (warning: number, critical: number) => ({ warning, critical });

// --- Delivery ---

const MAIL_FAILED = "The mail server rejected the sign-in name or the password.";
const mailFails = () => mockSays("failing");

export const mail = mockSection({
  id: "email",
  name: "Email",
  path: "/settings/smtp",
  saved: { enabled: true, host: "smtp.example.com", port: 587, username: "mailer@example.com", from: "platform@example.com", from_name: "ACME Data Platform", tls_mode: "starttls" },
  usual: { enabled: false, port: 587, tls_mode: "starttls" },
  more: () => ({ password_set: !unset(), ...(mockSays("off") ? { enabled: false } : {}) }),
  facts: () => ({
    sent: 34, last_sent_at: hoursAgo(0.3), waiting: mockSays("off") ? 12 : 0, attempts: 5, kept_days: 7, password_changed_at: daysAgo(40), password_changed_by: LISA,
    ...(mailFails() ? { not_sent: 4, last_not_sent_at: hoursAgo(0.2), not_sent_in_a_row: 4, failure: "sign_in", reason: MAIL_FAILED } : { not_sent: 0, not_sent_in_a_row: 0 }),
  }),
  attention: () => (mailFails() ? "The last 4 emails could not be sent" : ""),
  refuse: (b) => (b.host !== valueNow("host") && !b.password ? "The server changed. Type the password again: the stored one is only sent to the server it was saved for." : undefined),
  keep: ({ password: _password, ...rest }) => rest,
  other: { port: 465 },
});
const valueNow = (key: string) => mail.saved[key];

mockSection({
  id: "general-feedback",
  name: "General feedback",
  path: "/settings/general-feedback",
  saved: { recipients: { people: ["feedback@example.com"], personas: ["admin"], channels: [] }, acknowledge_author: true },
  usual: { recipients: { people: [], personas: ["admin"], channels: [] }, acknowledge_author: false },
  facts: () => ({ posts: 8, unanswered: 3, newest_unanswered: { id: "thr_fb_1", text: "The stores in the north are missing from the weekly report since Monday.", by: "david.park@example.com", at: hoursAgo(5) } }),
  other: { acknowledge_author: false },
});

mockSection({
  id: "platform-feedback",
  name: "Platform feedback",
  path: "/settings/platform-feedback",
  saved: { enabled: true, recipients: { people: [], personas: ["admin"], channels: ["ops-alerts"] }, personas: [], session_limit: 5 },
  usual: { enabled: false, recipients: nobody, personas: [], session_limit: 5, persona_daily_limit: 50 },
  more: () => (mockSays("off") ? { enabled: false } : {}),
  facts: () => ({ reports: 33, blocked: 20, ideas: 13, refused: 4, yesterday: [{ persona: "analyst", reports: 6 }, { persona: "data-engineer", reports: 2 }] }),
  other: { session_limit: 8 },
});

// --- Alerts and limits ---

mockSection({
  id: "api-changes",
  name: "API changes",
  path: "/settings/api-changes",
  saved: { recipients: { people: [], personas: ["data-engineer"], channels: ["ops-alerts"] } },
  usual: { recipients: nobody },
  facts: () => ({
    total: 6,
    checked: mockSays("unchecked") ? [] : [
      { id: "shop-api", name: "Shop API", every_seconds: 86400, last_checked_at: hoursAgo(7), last_changed_at: daysAgo(12) },
      { id: "courier", name: "Courier", every_seconds: 604800, last_checked_at: daysAgo(2), last_error: "the address answered 404" },
    ],
  }),
  other: { recipients: { people: [SARAH], personas: ["data-engineer"], channels: ["ops-alerts"] } },
});

export const appdbHealth = mockSection({
  id: "application-databases",
  name: "Application databases",
  path: "/appdb-health/settings",
  saved: { recipients: { people: [], personas: ["data-engineer"], channels: [] }, interval_seconds: 600, connections_percent: level(70, 90) },
  usual: {
    recipients: nobody, interval_seconds: 300, history_days: 30, long_running_seconds: 60,
    transaction_id_age: level(500_000_000, 1_000_000_000), idle_in_transaction_seconds: level(300, 1800), connections_percent: level(80, 95),
    invalid_indexes: level(1, 0), dead_tuple_percent: level(20, 50), drift_objects: level(1, 0),
  },
  facts: () => ({
    now: { transaction_id_age: { value: 41_200_000, of: "store-app" }, idle_in_transaction_seconds: { value: 0 }, connections_percent: { value: 74, of: "store-app" }, invalid_indexes: { value: 0 }, dead_tuple_percent: { value: 11.4, of: "visits" }, drift_objects: { value: 0 } },
    over: [{ key: "store-app/connections_percent", level: "warning", title: "store-app: 74% of the connections are in use", since: hoursAgo(3) }],
  }),
  attention: () => "1 database is over a level",
  other: { interval_seconds: 900, history_days: 60 },
});

const queue = { enabled: false, pending_threshold: 0, oldest_pending_days: 0, cooldown_hours: 24, recipients: nobody };
const waiting = (name: string, days: number, by: string, from?: string) => ({ id: `item-${days}`, name, at: daysAgo(days), by, ...(from ? { from } : {}) });
const off = () => (mockSays("off") ? { enabled: false } : {});

mockSection({
  id: "approvals-queue",
  name: "Approvals",
  path: "/settings/approval-queue-alert",
  saved: { enabled: true, pending_threshold: 5, oldest_pending_days: 2, cooldown_hours: 12, remind_person_days: 2, show_others_days: 5, recipients: { people: [SARAH], personas: ["admin"], channels: [] } },
  usual: { ...queue, remind_person_days: 2, show_others_days: 5 },
  more: off,
  facts: () => ({ waiting: 7, oldest_at: daysAgo(6), first: [waiting("Daily price update", 6, "david.park@example.com"), waiting("Close the till reports", 3, LISA), waiting("Weekly report for a store", 1, "emily.watson@example.com")] }),
  attention: () => (mockSays("nobody") ? "Nobody is told" : ""),
  other: { pending_threshold: 10 },
});

mockSection({
  id: "connection-revocations",
  name: "Connection sign-in",
  path: "/settings/connection-alert",
  saved: { enabled: true, recipients: { people: ["platform-admin@example.com"], personas: [], channels: ["ops-alerts"] } },
  usual: { enabled: true, escalate_after_hours: 24, recipients: nobody },
  more: off,
  also_told: "whoever signed in the connection",
  facts: () => (mockSays("quiet") ? [] : [{ kind: "api", name: "invoices", description: "Invoices of the accounting system.", at: daysAgo(2), signed_in_by: "david.park@example.com", others_told_at: daysAgo(1) }]),
  attention: () => (mockSays("quiet") ? "" : "1 connection is signed out"),
  other: { escalate_after_hours: 48 },
});

mockSection({
  id: "knowledge-review",
  name: "Knowledge review",
  path: "/settings/review-queue-alert",
  saved: { enabled: true, pending_threshold: 25, oldest_pending_days: 30, recipients: { people: [], personas: ["admin"], channels: [] } },
  usual: queue,
  more: off,
  facts: () => ({ waiting: 12, oldest_at: daysAgo(19), first: [waiting("Returns are booked on the day they arrive", 19, "an agent of david.park@example.com"), waiting("Store 14 closed in October", 8, LISA)] }),
  other: { cooldown_hours: 48 },
});

mockSection({
  id: "run-failures",
  name: "Failed runs",
  path: "/settings/script-run-alert",
  saved: { recipients: { people: [], personas: [], channels: ["ops-alerts"] } },
  usual: { recipients: nobody },
  also_told: "the owner of the automation",
  facts: () => (mockSays("quiet") ? { runs: 0, automations: [] } : { runs: 9, automations: [{ id: "script-002", name: "Dormant Accounts", runs: 6, last_at: hoursAgo(4) }, { id: "script-005", name: "Nightly Orders Load", runs: 3, last_at: daysAgo(3) }] }),
  other: { recipients: { people: [LISA], personas: [], channels: ["ops-alerts"] } },
});

mockSection({
  id: "storage",
  name: "Storage",
  path: "/settings/storage",
  saved: {
    recipients: { people: [], personas: ["admin"], channels: ["ops-alerts"] }, database_limit_bytes: 200 * GIB, budgets: { "acme-portal-assets": 500 * GIB, "acme-resources": 100 * GIB },
    seaweedfs: { master_url: "http://seaweedfs-master:9333", volume_urls: ["http://seaweedfs-volume-1:8080"] },
  },
  usual: { recipients: nobody, database_limit_bytes: 0, budgets: {}, seaweedfs: { master_url: "", volume_urls: [] }, history_days: 90, used_percent: level(80, 90), days_left: level(60, 14) },
  facts: () => ({
    now: { used_percent: { value: 84, of: "bucket acme-portal-assets" }, days_left: { value: 41, of: "bucket acme-portal-assets" } },
    over: [{ key: "bucket:acme-portal-assets", level: "warning", title: "Bucket acme-portal-assets: 84% used", since: daysAgo(2) }],
    installed: { "acme-portal-assets": 400 * GIB },
  }),
  attention: () => "Bucket acme-portal-assets is 84% full",
  other: { history_days: 180 },
});

mockSection({
  id: "webhooks",
  name: "Webhooks",
  path: "/settings/webhook-alert",
  saved: {
    recipients: { people: [], personas: [], channels: ["ops-alerts"] },
    sources: { "shop-orders": { silent_after_minutes: 120, unauthorized_percent: level(20, 40) }, "old-courier": { silent_after_minutes: 1440 } },
  },
  usual: {
    recipients: nobody, sources: {}, spool_fill_percent: level(50, 80), spool_age_percent: level(25, 60), drain_failures: level(3, 10), drain_failing_minutes: 5, not_reporting_seconds: 120, spool_volume_free_percent: level(25, 10),
    defaults: { refusal_minutes: 5, unauthorized_percent: level(10, 0), ack_p99_ms: level(1000, 5000), compaction_overdue_minutes: level(1, 30), silent_after_minutes: 0 },
  },
  facts: () => ({
    now: { spool_fill_percent: { value: 3, of: "server 2" }, spool_age_percent: { value: 1, of: "server 2" }, drain_failures: { value: 0 }, spool_volume_free_percent: { value: 62, of: "server 1" }, "defaults.unauthorized_percent": { value: 0 }, "defaults.ack_p99_ms": { value: 84, of: "shop-orders" }, "defaults.compaction_overdue_minutes": { value: 0 } },
    over: [], sources: [{ name: "shop-orders", received: true, watched: true }, { name: "courier-status", received: true, watched: false }, { name: "email-events", received: false, watched: false }], gone: ["old-courier"],
  }),
  attention: () => "1 source with its own levels is gone",
  other: { drain_failing_minutes: 15 },
});

// --- Content ---

export const mapValues = { regions: mockMapRegions };
const MAPS = { enabled: false, s3_connection: "", bucket: "", max_zoom: 14, source_url: "", allowed_origins: [] };

export const maps = mockSection({
  id: "maps",
  name: "Maps",
  path: "/settings/maps",
  saved: { enabled: true, max_zoom: 14 },
  usual: MAPS,
  // The route answers its values under `settings`, beside the regions.
  more: () => ({ settings: { ...MAPS, ...maps.saved, resolved_bucket: "managed-resources", ...off() }, regions: mapValues.regions, presets: mockMapPresets }),
  attention: () => (mapValues.regions.some((r) => r.state === "failed") ? "1 region could not be fetched" : ""),
  other: { max_zoom: 12 },
});

export const sites = mockSection({
  id: "sites",
  name: "Sites",
  path: "/settings/sites",
  saved: { pages_domain: "pages.example.net", domain_target: "edge.example.net", domain_addresses: ["203.0.113.10"], releases_keep: 20 },
  usual: {
    pages_domain: "", domain_target: "", domain_addresses: [], dns_instructions: "", max_release_files: 20_000, max_file_bytes: 64 * MIB, max_release_bytes: 2 * GIB, crawl_max_pages: 2000, crawl_max_bytes: 512 * MIB,
    releases_keep: 0, releases_mode: "report", traffic_enabled: true, traffic_minute_hours: 48, traffic_hour_days: 90, identity_private_cidrs: ["10.0.0.0/8"],
  },
  configured: ["max_release_files", "identity_private_cidrs"],
  more: () => ({ dns_instructions: dns.text }),
  facts: () => ({ sites: 9, applications: 4, largest_files: 3120, largest_bytes: 412 * MIB, last_cleanup: { at: hoursAgo(9), mode: "report", releases: 14, bytes: 3.2 * GIB, failed: 0 } }),
  refuse: (b) => (String(b.pages_domain).includes("portal.") ? "The pages domain holds the portal. Choose another one." : undefined),
  keep: (b) => {
    if (typeof b.dns_instructions === "string") dns.text = b.dns_instructions;
    if (Array.isArray(b.domain_addresses)) setDomainAddresses(b.domain_addresses.map(String));
    return b;
  },
  other: { releases_keep: 50 },
});

export const EMBED_HOSTS = ["https://www.youtube-nocookie.com", "https://player.vimeo.com", "https://fast.wistia.net"];

mockSection({
  id: "embed-hosts",
  name: "Embedded content",
  path: "/settings/embed-hosts",
  saved: { hosts: [...EMBED_HOSTS, "https://dashboards.example.com"] },
  usual: { hosts: EMBED_HOSTS },
  configured: ["hosts"],
  facts: () => ({ hosts: [{ host: "player.vimeo.com", assets: 4 }, { host: "dashboards.example.com", assets: 11 }], assets: 13, unread: 0 }),
  keep: (b) => ({ hosts: (b.hosts as string[]).map((h) => (h.startsWith("https://") ? h : `https://${h}`)) }),
  other: { hosts: [...EMBED_HOSTS, "https://maps.example.com"] },
});

const LIMITS: Values = { max_upload_bytes: GIB, extract_max_members: 100_000, extract_max_member_bytes: 2 * GIB, extract_max_total_bytes: 4 * GIB, zip_max_bytes: 10 * GIB };

const resources = mockSection({
  id: "resources",
  name: "Resources",
  path: "/settings/resources",
  saved: { extract_max_members: 20_000 },
  usual: LIMITS,
  configured: ["max_upload_bytes"],
  more: () => ({ limits: Object.fromEntries(Object.entries(LIMITS).map(([k, usual]) => [k, { value: resources.saved[k] || usual, unset_value: usual }])) }),
  other: { extract_max_members: 50_000 },
});

/** The largest upload in force, which /me tells the upload dialogs. */
export const mockUploadLimit = () => Number(resources.saved.max_upload_bytes || LIMITS.max_upload_bytes);

// --- Deployment ---

const answers = () => !mockSays("down");

const scanner = mockSection({
  id: "file-scanner",
  name: "Virus scanner",
  path: "/settings/file-scan",
  saved: { enabled: true, address: "clamd:3310" },
  usual: { enabled: false, address: "", timeout_seconds: 15, max_bytes: 25 * MIB },
  more: () => {
    if (mockSays("off")) return { enabled: false, status: "off" };
    if (!scanner.saved.enabled) return { status: "off" };
    return answers() ? { status: "answering" } : { status: "unreachable", status_kind: "no_name", status_message: "There is no computer with this name." };
  },
  facts: () => [{ kind: "form", id: "contact", name: "contact" }, { kind: "script", id: "script-002", name: "Dormant Accounts" }],
  attention: () => (answers() ? "" : "The scanner does not answer"),
  other: { timeout_seconds: 30 },
});

// --- Access ---

export const personaRule = mockSection({ id: "personas", name: "Personas", path: "/settings/personas", saved: { combine: "priority" }, usual: { combine: "priority" }, other: { combine: "priority" } });

mockSection({
  id: "access-requests",
  name: "Access requests",
  path: "/settings/access-requests",
  saved: { expire_days: 30 },
  usual: { expire_days: 14, reveal_names: true },
  configured: ["reveal_names"],
  facts: () => ({ waiting: 7 }),
  other: { expire_days: 60 },
});

mockSection({
  id: "draft-limits",
  name: "Draft limits",
  path: "/settings/draft-limits",
  saved: { personas: [{ persona: "data-engineer", seconds: 300 }, { persona: "old-team", seconds: 600 }] },
  usual: { personas: [] },
  more: () => ({ max_seconds: 900, default_seconds: 60, per_person: 2, per_replica: 8, unknown_personas: ["old-team"] }),
  attention: () => "1 persona no longer exists",
  other: { personas: [{ persona: "data-engineer", seconds: 600 }] },
});
