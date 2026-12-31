import type { SearchedSetting } from "@/lib/settings";
import type { SectionId } from "./sectionList";

// What the search of Settings looks through (#3502): each section and each of
// its settings, by its name and by the other words people have for it. A
// setting that is not on the page until something is chosen says the way to it.

interface Searched {
  words: string;
  settings: SearchedSetting[];
}

const one = (id: string, label: string, words = "", way?: string): SearchedSetting => ({ id, label, words, ...(way ? { way } : {}) });

const told = (words = "") => one("recipients", "Recipients", `recipients who is told alerts notify email slack ${words}`);
const pressEdit = (what: string) => `Each ${what} has its own setting. Select Edit next to the ${what}.`;
const whenOn = (what: string) => `Shown when “${what}” is on.`;

export const SEARCH_WORDS: Record<SectionId, Searched> = {
  email: {
    words: "smtp mail server outgoing delivery notifications",
    settings: [
      one("enabled", "Send email", "enabled notifications turn off"),
      one("host", "Server", "smtp host address"),
      one("tls_mode", "Encryption", "smtp tls ssl starttls encryption"),
      one("port", "Port", "smtp 587 465 25 2525"),
      one("username", "Username", "user name account login sign-in"),
      one("password", "Password", "smtp secret credentials"),
      one("from", "Sender address", "from"),
      one("from_name", "Sender name", "from display"),
    ],
  },
  channels: {
    words: "slack mattermost webhook email list chat destination",
    settings: [
      one("add", "Add channel", "slack mattermost webhook email", "Select Add channel above the list."),
      one("hourly", "Rate limit, messages per hour", "limit rate max maximum most hour", pressEdit("channel")),
      one("repeat", "Suppress repeated alerts for", "repeat window duplicate hold back same", pressEdit("channel")),
      one("daily", "Send once a day", "digest daily summary", pressEdit("channel")),
    ],
  },
  "general-feedback": { words: "inbox author receipt post", settings: [told(), one("acknowledge_author", "Send a receipt to the author", "receipt acknowledge confirmation author writer arrived")] },
  "platform-feedback": {
    words: "agents report blocked improvements problems ideas",
    settings: [
      told(),
      one("enabled", "Allow AI agents to report problems and ideas", "turn off collect"),
      one("personas", "Allow reports from", "persona whose", whenOn("Allow AI agents to report problems and ideas")),
      one("session_limit", "Reports per session", "limit most reports", whenOn("Allow AI agents to report problems and ideas")),
      one("persona_daily_limit", "Reports per day, for each persona", "limit most reports", whenOn("Allow AI agents to report problems and ideas")),
    ],
  },
  "api-changes": { words: "catalog deprecated openapi version", settings: [told("catalog")] },
  "application-databases": {
    words: "postgres health sample threshold sql",
    settings: [
      told(),
      one("transaction_id_age", "Transactions since the last vacuum", "wraparound xid vacuum freeze clean-up"),
      one("idle_in_transaction_seconds", "Oldest open transaction", "idle lock left open"),
      one("connections_percent", "Connections in use", "pool max limit"),
      one("invalid_indexes", "Invalid indexes", "broken index"),
      one("dead_tuple_percent", "Space used by deleted rows", "dead tuples bloat vacuum"),
      one("drift_objects", "Differences from the migrations", "drift schema"),
      one("interval_seconds", "Check every", "interval sample often"),
      one("history_days", "Keep history for", "history retention days"),
      one("long_running_seconds", "Report a query as long-running after", "slow query"),
    ],
  },
  "approvals-queue": {
    words: "requests pending waiting queue",
    settings: [
      told(),
      one("enabled", "Send reminders about waiting approvals", "turn off queue"),
      one("pending_threshold", "Number of requests waiting", "threshold pending count queue", whenOn("Send reminders about waiting approvals")),
      one("oldest_pending_days", "Waiting longer than", "age pending days", whenOn("Send reminders about waiting approvals")),
      one("cooldown_hours", "Remind again after", "repeat cooldown remind tell", whenOn("Send reminders about waiting approvals")),
      one("remind_person_days", "Remind them after", "person assigned taken handed days", whenOn("Send reminders about waiting approvals")),
      one("show_others_days", "Show to all administrators after", "person assigned overdue late days escalate", whenOn("Send reminders about waiting approvals")),
    ],
  },
  "connection-revocations": {
    words: "signed out sign in again token expired reconnect",
    settings: [
      told(),
      one("enabled", "Alert when a connection is signed out", "turn off revoked"),
      one("escalate_after_hours", "Notify the other recipients after", "escalate hours", whenOn("Alert when a connection is signed out")),
    ],
  },
  "knowledge-review": {
    words: "suggestions insights pending waiting queue",
    settings: [
      told(),
      one("enabled", "Send reminders about waiting suggestions", "turn off queue"),
      one("pending_threshold", "Number of suggestions waiting", "threshold pending count queue", whenOn("Send reminders about waiting suggestions")),
      one("oldest_pending_days", "Waiting longer than", "age pending days", whenOn("Send reminders about waiting suggestions")),
      one("cooldown_hours", "Remind again after", "repeat cooldown remind tell", whenOn("Send reminders about waiting suggestions")),
    ],
  },
  "run-failures": { words: "automation script failed error job", settings: [told("automation failed")] },
  storage: {
    words: "capacity bucket budget database disk seaweedfs space full",
    settings: [
      told(),
      one("used_percent", "Space used", "capacity percent full threshold room"),
      one("days_left", "Days until full", "forecast growth"),
      one("database_limit_bytes", "Database size limit", "limit quota postgres size"),
      one("budgets", "Bucket size limits", "limit bucket s3 quota budget"),
      one("master_url", "SeaweedFS master address", "disks cluster"),
      one("volume_urls", "SeaweedFS volume server addresses", "seaweedfs disks cluster"),
      one("history_days", "Keep history for", "history days retention"),
    ],
  },
  webhooks: {
    words: "spool drain p99 compaction receiver silent events incoming",
    settings: [
      told(),
      one("unauthorized_percent", "Rejected signatures", "401 signature refused not signed in"),
      one("ack_p99_ms", "Slow responses", "p99 latency"),
      one("compaction_overdue_minutes", "Delayed file packing", "compaction"),
      one("sources", "Custom thresholds for a source", "silent quiet override levels"),
      one("refusals", "Events lost", "refusals spool_full write_failed buffer_full stored"),
      one("spool_fill_percent", "Buffer used", "spool full"),
      one("spool_age_percent", "Longest wait in the buffer", "spool age"),
      one("drain_failures", "Consecutive failures", "drain"),
      one("spool_volume_free_percent", "Free disk space", "spool volume room"),
      one("drain_failing_minutes", "Event storage failing for", "spool drain moving"),
      one("not_reporting_seconds", "Server not reporting for", "spool down silent"),
    ],
  },
  maps: {
    words: "region street openstreetmap pmtiles tiles",
    settings: [
      one("enabled", "Show streets on maps", "turn off basemap"),
      one("regions", "Add region", "city country area download pmtiles", "Select Add region above the list of regions."),
      one("max_zoom", "Level of detail", "zoom"),
      one("allowed_origins", "Allowed websites", "allowed sites origins cors other show maps"),
      one("kept", "Store map files in", "s3 bucket storage connection kept"),
      one("s3_connection", "Storage connection", "s3 storage", "Shown when “Another storage connection” is chosen under “Store map files in”."),
      one("bucket", "Bucket", "s3 storage"),
      one("source", "Map source", "openstreetmap planet pmtiles data"),
      one("source_url", "File URL", "address pmtiles", "Shown when “Your own file” is chosen under “Map source”."),
    ],
  },
  sites: {
    words: "pages domain dns release cleanup traffic website hosting",
    settings: [
      one("pages_domain", "Pages domain", "hostname address wildcard"),
      one("domain_target", "CNAME target for custom domains", "cname dns records target edge point"),
      one("domain_addresses", "IP addresses for custom domains", "ip ipv4 ipv6 dns records point"),
      one("dns_instructions", "Custom domain instructions", "dns records markdown cname"),
      one("max_release_files", "Files per release", "limit"),
      one("max_file_bytes", "Largest file", "limit size upload"),
      one("max_release_bytes", "Release size", "limit size"),
      one("crawl_max_pages", "Pages per website copy", "crawl import limit most"),
      one("all", "Keep releases", "retention history versions releases old"),
      one("releases_keep", "Number of releases to keep", "retention history versions number", "Shown when “Only the newest” is chosen under “Keep releases”."),
      one("releases_mode", "Daily cleanup", "delete old releases retention", "Shown when “Only the newest” is chosen under “Keep releases”."),
      one("traffic_enabled", "Collect traffic statistics", "traffic statistics visits analytics count requests"),
      one("traffic_minute_hours", "Keep per-minute data for", "traffic history", whenOn("Collect traffic statistics")),
      one("traffic_hour_days", "Keep per-hour data for", "traffic history", whenOn("Collect traffic statistics")),
      one("identity_private_cidrs", "Allowed private address ranges", "cidr identity provider internal network"),
    ],
  },
  "embed-hosts": { words: "allowlist iframe video youtube vimeo wistia frame websites", settings: [one("hosts", "Allowed websites", "allow frame embed domain youtube")] },
  attributes: {
    words: "group field option choice billing code metadata custom",
    settings: [
      one("groups", "Attribute groups", "group fields", "Open a group to see its attributes. Use Add group to create one."),
      one("options", "Choice options", "option merge spelling", "Each choice attribute has its own options. Open the attribute’s menu and select Edit."),
    ],
  },
  logs: {
    words: "logbook tracker tracking entries record log hours time timesheet expenses mileage approval sign-off visit field budget report add up",
    settings: [
      one("log-fields", "Fields of a logbook", "field type option unit required", "Open a logbook to see its fields. Use New logbook to create one."),
      one("log-budget", "Budget of a logbook", "budget compare used left over attribute", "Open a logbook that has a field that adds up."),
    ],
  },
  resources: {
    words: "folder zip download upload archive extract size limit",
    settings: [
      one("max_upload_bytes", "Largest upload", "upload limit size"),
      one("extract_max_members", "Files in an archive", "unpack archive zip number"),
      one("extract_max_member_bytes", "Largest file in an archive", "unpack archive zip size"),
      one("extract_max_total_bytes", "Unpacked size of an archive", "unpack archive zip size"),
      one("zip_max_bytes", "Folder download size", "zip limit size"),
    ],
  },
  "bot-checks": {
    words: "captcha turnstile hcaptcha spam proof of work robots flood",
    settings: [
      one("add", "Add bot check", "turnstile hcaptcha proof of work", "Select Add bot check above the list."),
      one("how", "Difficulty", "difficulty level hard", "Available for bot checks that use proof of work. Select Edit next to the bot check."),
      one("key", "Site key", "turnstile hcaptcha secret", "Available for bot checks that use Cloudflare Turnstile or hCaptcha. Select Edit next to the bot check."),
      one("rate", "Increase the difficulty after", "rate flood attack", pressEdit("bot check")),
    ],
  },
  integrations: {
    words: "site routing script automation ingress proxy dns network hostname",
    settings: [
      one("routing", "Site routing", "automation script ingress proxy", "The first card shows the automation in use."),
      one("often", "Run at least every", "interval minutes often", "In the menu of Site routing: Change the schedule."),
    ],
  },
  references: { words: "scheme word mcp link reference_scheme", settings: [] },
  "file-scanner": {
    words: "virus antivirus anti-virus clamav clamd malware upload",
    settings: [
      one("enabled", "Scan uploaded files", "virus turn off"),
      one("address", "ClamAV server address", "host port clamd", whenOn("Scan uploaded files")),
      one("timeout_seconds", "Timeout", "timeout", whenOn("Scan uploaded files")),
      one("max_bytes", "Largest file to scan", "limit size", whenOn("Scan uploaded files")),
    ],
  },
  "refused-addresses": { words: "egress cidr ip range blocked network firewall deny_cidrs", settings: [] },
  personas: { words: "combine priority several roles access", settings: [one("combine", "When several personas apply", "combine highest priority several roles together")] },
  "access-requests": {
    words: "permission locked share ask owner",
    settings: [one("reveal_names", "Show the item’s name", "title reveal private"), one("expire_days", "Requests expire after", "expire days")],
  },
  "draft-limits": { words: "automation test run timeout script seconds minutes", settings: [one("personas", "Longer limits for personas", "minutes limit draft")] },
};
