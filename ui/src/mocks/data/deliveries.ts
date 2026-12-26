import type { Batch, DeliveriesAnswer, Delivery, DeliveryPage, DeliveryReason } from "@/api/admin/hooks/deliveries";
import { mockAssets } from "./assets";

// The emails and the messages to channels that the platform sent, or tried to
// (#3440): a mail server that was down for an afternoon, addresses that do not
// exist, and channels that are gone or off.

const MINUTE = 60_000;
const HOUR = 60;
const DAY = 24 * HOUR;
const NOW = Date.now();
const ago = (minutes: number) => new Date(NOW - minutes * MINUTE).toISOString();

export const MOCK_DELIVERY_REASONS: Record<string, Pick<DeliveryReason, "name" | "help" | "where"> & { error: string }> = {
  no_answer: { name: "The mail server did not respond", help: "Check the server address in the settings and that the server is running.", where: "email", error: "No mail server responded at this address and port." },
  address: { name: "The mail server rejected the recipient address", help: "Check the address in the person’s account.", where: "person", error: "The mail server rejected the recipient address of the person." },
  channel_gone: { name: "The channel was deleted", help: "Choose another channel in the automation.", where: "channels", error: 'channel "store-updates" no longer exists' },
  channel_off: { name: "The channel is turned off", help: "Turn the channel on, then send it again.", where: "channels", error: 'channel "ops-alerts" is disabled' },
};

type Row = Delivery & Pick<DeliveryPage, "about"> & { batch?: string };

const KINDS: Record<string, string> = {
  share: "Share", comment: "Feedback", mention: "Mention", approval: "Approval", alert: "Alert", script_run: "Automation", connection_auth: "Connection", verification: "Verification", channel: "Channel", message: "Message", review_queue: "Knowledge review", account: "Account",
};

const PEOPLE = ["sarah.chen@example.com", "marcus.johnson@example.com", "rachel.thompson@example.com", "david.park@example.com", "jennifer.martinez@example.com", "kevin.wilson@example.com", "amanda.lee@example.com", "emily.watson@example.com"];
const asset = mockAssets[0]!;

const SUBJECTS: [kind: string, subject: string][] = [
  ["share", "lisa.chang@example.com shared “Q3 revenue by region” with you"],
  ["mention", "amanda.lee@example.com named you on “Warehouse cost review”"],
  ["comment", "3 updates in your daily summary"],
  ["approval", "A request to change prices in the shop waits for you"],
  ["script_run", "“Daily sales report” failed"],
  ["verification", "“Verified” on “Customer churn, by the month in which they became a customer, with the forecast for the coming quarter” ends in 7 days"],
  ["message", "Numbers for the board meeting"],
];

function seed(id: number, minutes: number, more: Partial<Row>): Row {
  const [kind, subject] = SUBJECTS[id % SUBJECTS.length]!;
  const status = more.status ?? "sent";
  const reason = more.reason ? MOCK_DELIVERY_REASONS[more.reason] : undefined;
  return {
    id: String(id), subject, kind, kind_name: KINDS[more.kind ?? kind] ?? kind, status, to: PEOPLE[id % PEOPLE.length], has_account: true, from: "lisa.chang@example.com", tries: status === "failed" ? 5 : status === "sent" ? 1 : 0,
    reason_name: reason?.name, error: reason?.error, can_resend: status === "failed", created_at: ago(minutes), sent_at: status === "sent" ? ago(minutes - 0.1) : undefined,
    about: { kind: "asset", id: asset.id, name: asset.name }, ...more,
  };
}

const CHANNEL = { to: undefined, has_account: false, kind: "channel", from: "script:feed-monitor", about: { kind: "automation", id: "scr-7", name: "Feed monitor" } } satisfies Partial<Row>;

let rows: Row[] = [
  seed(5200, 4, { status: "sending", subject: "Weekly revenue report" }),
  seed(5199, 9, { status: "pending", tries: 1, reason: "no_answer", next_at: ago(-6) }),
  seed(5198, 18, { status: "pending", tries: 2, reason: "no_answer", next_at: ago(-14), sent_to: "kevin.mobile@example.com" }),
  seed(5197, 30, { ...CHANNEL, channel: "ops-alerts", subject: "Orders feed is 41 minutes behind", repeats: 3 }),
  seed(5196, 60, { status: "pending", digest: true, kind: "comment", subject: "3 updates in your daily summary", next_at: ago(-9 * HOUR) }),
  seed(5195, 75, { status: "failed", reason: "address", to: "sam.old@example.com", has_account: false, subject: "marcus.johnson@example.com shared “Returns by reason” with you", about: { kind: "asset", id: "ast-gone", name: "Returns by reason", gone: true } }),
  seed(5194, 200, { ...CHANNEL, status: "failed", reason: "channel_gone", channel: "store-updates", subject: "Stores that opened late", can_resend: false, why_not: "Its channel was deleted." }),
  seed(5193, 260, { ...CHANNEL, status: "failed", reason: "channel_off", channel: "finance-reports", subject: "Month-end numbers are in", can_resend: false, why_not: "Its channel is turned off." }),
  ...Array.from({ length: 52 }, (_, i) => seed(5190 - i, DAY + 40 + i * 5, { status: "failed", reason: "no_answer" })),
  ...Array.from({ length: 170 }, (_, i) => seed(5130 - i, 2 * DAY + i * 11 * HOUR, i % 9 === 0 ? { ...CHANNEL, channel: "ops-alerts", subject: "Orders feed is behind" } : i % 13 === 0 ? { tries: 2 } : i % 11 === 0 ? { digest: true } : {})),
];

export const mockDeliveries = () => rows;
export const mockDeliveryKind = (kind: string) => KINDS[kind] ?? kind;
export const mockWaitingEmails = () => rows.filter((d) => d.status === "pending" && !d.digest && d.to).length;

/** The failures of the whole history by reason, the most frequent first. */
export function mockDeliveryReasons(): DeliveryReason[] {
  return Object.entries(MOCK_DELIVERY_REASONS)
    .map(([value, { name, help, where }]) => {
      const at = rows.filter((d) => d.status === "failed" && d.reason === value).map((d) => d.created_at).sort();
      return { value, name, help, where, count: at.length, first_at: at[0] ?? "", newest_at: at[at.length - 1] ?? "" };
    })
    .filter((r) => r.count > 0)
    .sort((a, b) => b.count - a.count);
}

export const mockDeliveryFacts = (mail_server: DeliveriesAnswer["mail_server"] = "ready"): DeliveriesAnswer => ({ reasons: mockDeliveryReasons(), mail_server, kept_days_people: 90, kept_days_channels: 30, most_tries: 5 });

let batches = 0;
const asked = new Map<string, number>();

/** Sends failed ones again. They go out a few seconds later. */
export function mockSendAgain(chosen: Delivery[]): string {
  const batch = `batch-${++batches}`;
  const ids = new Set(chosen.map((d) => d.id));
  asked.set(batch, Date.now());
  rows = rows.map((d) => (ids.has(d.id) ? { ...d, status: "pending", tries: 0, reason: undefined, reason_name: undefined, error: undefined, can_resend: false, batch, resent_at: new Date().toISOString(), next_at: new Date().toISOString() } : d));
  return batch;
}

const LONG = 4_000;

export function mockBatch(batch: string): Batch | undefined {
  const at = asked.get(batch);
  if (at === undefined) return undefined;
  const done = Date.now() - at > LONG;
  if (done) rows = rows.map((d) => (d.batch === batch && d.status === "pending" ? { ...d, status: "sent", tries: 1, next_at: undefined, sent_at: new Date().toISOString() } : d));
  const of = rows.filter((d) => d.batch === batch);
  const count = (status: string) => of.filter((d) => d.status === status).length;
  return { batch, resent_at: new Date(at).toISOString(), total: of.length, sending: 0, waiting: count("pending"), retrying: 0, sent: count("sent"), failed: count("failed") };
}
