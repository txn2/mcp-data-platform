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

const told = (words = "") => one("recipients", "People, personas and channels", `who is told recipients alerts notify email slack ${words}`);
const pressEdit = (what: string) => `Each ${what} has its own. Press Edit beside the ${what}.`;
const whenOn = (what: string) => `It is there while “${what}” is on.`;

export const SEARCH_WORDS: Record<SectionId, Searched> = {
  email: {
    words: "smtp mail server outgoing delivery notifications",
    settings: [
      one("enabled", "Send email", "enabled notifications turn off"),
      one("host", "Server", "smtp host address"),
      one("tls_mode", "Connection", "smtp tls ssl starttls encryption"),
      one("port", "Port", "smtp 587 465 25 2525"),
      one("username", "Sign-in name", "user account login"),
      one("password", "Password", "smtp secret credentials"),
      one("from", "Sender address", "from"),
      one("from_name", "Sender name", "from display"),
    ],
  },
  channels: {
    words: "slack mattermost webhook email list chat destination",
    settings: [
      one("add", "Add a channel", "slack mattermost webhook email", "Press Add a channel at the top of the list."),
      one("hourly", "Most messages in an hour", "limit rate max maximum", pressEdit("channel")),
      one("repeat", "Hold back the same alert", "repeat window duplicate", pressEdit("channel")),
      one("daily", "Once a day", "digest daily summary", pressEdit("channel")),
    ],
  },
  "general-feedback": { words: "inbox author receipt post", settings: [told(), one("acknowledge_author", "Email the writer that the post has arrived", "receipt acknowledge confirmation author")] },
  "platform-feedback": {
    words: "agents report blocked improvements problems ideas",
    settings: [
      told(),
      one("enabled", "AI agents can report problems and ideas", "turn off collect"),
      one("personas", "Agents of people who have", "persona whose", whenOn("AI agents can report problems and ideas")),
      one("session_limit", "In one session", "limit most reports", whenOn("AI agents can report problems and ideas")),
      one("persona_daily_limit", "In a day, for each persona", "limit most reports", whenOn("AI agents can report problems and ideas")),
    ],
  },
  "api-changes": { words: "catalog deprecated openapi version", settings: [told("catalog")] },
  "application-databases": {
    words: "postgres health sample threshold sql",
    settings: [
      told(),
      one("transaction_id_age", "Transactions since the last clean-up", "wraparound xid vacuum freeze"),
      one("idle_in_transaction_seconds", "Transaction left open", "idle lock"),
      one("connections_percent", "Connections in use", "pool max limit"),
      one("invalid_indexes", "Broken indexes", "invalid index"),
      one("dead_tuple_percent", "Deleted rows that still use space", "dead tuples bloat vacuum"),
      one("drift_objects", "Differences from the migrations", "drift schema"),
      one("interval_seconds", "Check every", "interval sample often"),
      one("history_days", "Keep the measurements for", "history retention days"),
      one("long_running_seconds", "A query is long-running after", "slow query"),
    ],
  },
  "approvals-queue": {
    words: "requests pending waiting queue",
    settings: [
      told(),
      one("enabled", "Tell people when approvals wait", "turn off queue"),
      one("pending_threshold", "Requests waiting", "threshold pending count queue", whenOn("Tell people when approvals wait")),
      one("oldest_pending_days", "The oldest has waited", "age pending days", whenOn("Tell people when approvals wait")),
      one("cooldown_hours", "Tell them again after", "repeat cooldown remind", whenOn("Tell people when approvals wait")),
    ],
  },
  "connection-revocations": {
    words: "signed out sign in again token expired reconnect",
    settings: [
      told(),
      one("enabled", "Tell people when a connection is signed out", "turn off revoked"),
      one("escalate_after_hours", "Tell more people after", "escalate hours", whenOn("Tell people when a connection is signed out")),
    ],
  },
  "knowledge-review": {
    words: "suggestions insights pending waiting queue",
    settings: [
      told(),
      one("enabled", "Tell people when suggestions wait", "turn off queue"),
      one("pending_threshold", "Suggestions waiting", "threshold pending count queue", whenOn("Tell people when suggestions wait")),
      one("oldest_pending_days", "The oldest has waited", "age pending days", whenOn("Tell people when suggestions wait")),
      one("cooldown_hours", "Tell them again after", "repeat cooldown remind", whenOn("Tell people when suggestions wait")),
    ],
  },
  "run-failures": { words: "automation script failed error job", settings: [told("automation failed")] },
  storage: {
    words: "capacity bucket budget database disk seaweedfs space full",
    settings: [
      told(),
      one("used_percent", "Room that is used", "capacity percent full threshold"),
      one("days_left", "Days until it is full", "forecast growth"),
      one("database_limit_bytes", "The database may grow to", "limit quota postgres size"),
      one("budgets", "Budgets for buckets", "limit bucket s3 quota"),
      one("master_url", "Address of the SeaweedFS master", "disks cluster"),
      one("volume_urls", "Addresses of the volume servers", "seaweedfs disks cluster"),
      one("history_days", "Keep the measurements for", "history days retention"),
    ],
  },
  webhooks: {
    words: "spool drain p99 compaction receiver silent events incoming",
    settings: [
      told(),
      one("unauthorized_percent", "Refused as not signed in", "401 signature"),
      one("ack_p99_ms", "Slow answers", "p99 latency"),
      one("compaction_overdue_minutes", "Files packed late", "compaction"),
      one("sources", "Sources with their own levels", "silent quiet override"),
      one("refusals", "Events that could not be stored", "refusals spool_full write_failed buffer_full"),
      one("spool_fill_percent", "Buffer that is used", "spool full"),
      one("spool_age_percent", "Longest wait", "spool age"),
      one("drain_failures", "Failed attempts in a row", "drain"),
      one("spool_volume_free_percent", "Free room on the disk", "spool volume"),
      one("drain_failing_minutes", "Moving events fails for", "spool drain"),
      one("not_reporting_seconds", "A server with waiting events does not report for", "spool down silent"),
    ],
  },
  maps: {
    words: "region street openstreetmap pmtiles tiles",
    settings: [
      one("enabled", "Show streets on maps", "turn off basemap"),
      one("regions", "Add a region", "city country area download pmtiles", "Press Add a region above the list of regions."),
      one("max_zoom", "Detail", "zoom"),
      one("allowed_origins", "Other websites that may show these maps", "allowed sites origins cors"),
      one("kept", "Kept in", "s3 bucket storage connection"),
      one("s3_connection", "Connection", "s3 storage", "Choose “Another storage connection” under “Kept in”."),
      one("bucket", "Bucket", "s3 storage"),
      one("source", "Map data", "openstreetmap planet pmtiles"),
      one("source_url", "Address of the file", "url pmtiles", "Choose “A file that you host” under “Map data”."),
    ],
  },
  sites: {
    words: "pages domain dns release cleanup traffic website hosting",
    settings: [
      one("pages_domain", "Pages domain", "hostname address wildcard"),
      one("domain_target", "Name that domains of sites point to", "cname dns records target edge"),
      one("domain_addresses", "Addresses that domains of sites point to", "ip ipv4 ipv6 dns records"),
      one("dns_instructions", "Instructions for adding a domain", "dns records markdown cname"),
      one("max_release_files", "Most files in a release", "limit"),
      one("max_file_bytes", "Largest file", "limit size upload"),
      one("max_release_bytes", "Largest release", "limit size"),
      one("crawl_max_pages", "Most pages when a website is copied", "crawl import limit"),
      one("all", "Keep", "retention history versions releases old"),
      one("releases_keep", "Releases to keep", "retention history versions number", "Choose “The newest ones” under “Keep”."),
      one("releases_mode", "Cleanup, once a day", "delete old releases retention", "Choose “The newest ones” under “Keep”."),
      one("traffic_enabled", "Count requests", "traffic statistics visits analytics"),
      one("traffic_minute_hours", "Keep the figures of each minute for", "traffic history", whenOn("Count requests")),
      one("traffic_hour_days", "Keep the figures of each hour for", "traffic history", whenOn("Count requests")),
      one("identity_private_cidrs", "Private address ranges", "cidr identity provider internal network"),
    ],
  },
  "embed-hosts": { words: "allowlist iframe video youtube vimeo wistia frame websites", settings: [one("hosts", "Websites", "allow frame embed domain youtube")] },
  attributes: {
    words: "group field option choice billing code metadata custom",
    settings: [
      one("groups", "Attribute groups", "group fields", "Each group opens to show its attributes. Add a group is at the top."),
      one("options", "Options of a choice", "option merge spelling", "Each attribute that is a choice has its own. Open its menu, and press Edit."),
    ],
  },
  resources: {
    words: "folder zip download upload archive extract size limit",
    settings: [
      one("max_upload_bytes", "Largest file", "upload limit size"),
      one("extract_max_members", "Most files in it", "unpack archive zip number"),
      one("extract_max_member_bytes", "Largest file in it", "unpack archive zip size"),
      one("extract_max_total_bytes", "All files together", "unpack archive zip size"),
      one("zip_max_bytes", "Largest folder download", "zip limit size"),
    ],
  },
  "bot-checks": {
    words: "captcha turnstile hcaptcha spam proof of work robots flood",
    settings: [
      one("add", "Add a bot check", "turnstile hcaptcha proof of work", "Press Add a bot check at the top of the list."),
      one("how", "How hard", "difficulty level", "A bot check with proof of work has this. Press Edit beside the bot check."),
      one("key", "Site key", "turnstile hcaptcha secret", "A bot check with Cloudflare Turnstile or hCaptcha has one. Press Edit beside the bot check."),
      one("rate", "Gets harder after", "rate flood attack", pressEdit("bot check")),
    ],
  },
  integrations: {
    words: "site routing script automation ingress proxy dns network hostname",
    settings: [
      one("routing", "Site routing", "automation script ingress proxy", "The first card shows which automation does it."),
      one("often", "Run it at least every", "interval minutes often", "It is in the menu of Site routing: Change how often it runs."),
    ],
  },
  references: { words: "scheme word mcp link reference_scheme", settings: [] },
  "file-scanner": {
    words: "virus antivirus anti-virus clamav clamd malware upload",
    settings: [
      one("enabled", "Scan files", "virus turn off"),
      one("address", "Address of the ClamAV server", "host port clamd", whenOn("Scan files")),
      one("timeout_seconds", "Wait for an answer", "timeout", whenOn("Scan files")),
      one("max_bytes", "Largest file that is scanned", "limit size", whenOn("Scan files")),
    ],
  },
  "refused-addresses": { words: "egress cidr ip range blocked network firewall deny_cidrs", settings: [] },
  personas: { words: "combine priority several roles access", settings: [one("combine", "The person gets", "combine highest priority several roles together")] },
  "access-requests": {
    words: "permission locked share ask owner",
    settings: [one("reveal_names", "Show the name of the item", "title reveal private"), one("expire_days", "A request ends after", "expire days")],
  },
  "draft-limits": { words: "automation test run timeout script seconds minutes", settings: [one("personas", "Personas that may test for longer", "minutes limit draft")] },
};
