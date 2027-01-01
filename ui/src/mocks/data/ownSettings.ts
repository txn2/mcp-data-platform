import type { MyAPIKey } from "@/api/portal/hooks/apiKeys";
import type { MailboxPasswordCard } from "@/api/portal/hooks/mailboxPasswords";
import type { NotificationMode, NotificationPrefs } from "@/api/portal/hooks/notifications";
import { mockAgo as ago } from "./access";

// What the signed-in person of the mock portal set for themselves (#3433, #3434).

const LISA = "lisa.chang@example.com";
const now: NotificationMode = "immediate";

/** The next 13:00 UTC, when the daily email goes out. */
function nextDaily() {
  const at = new Date();
  at.setUTCHours(13, 0, 0, 0);
  if (at.getTime() < Date.now()) at.setUTCDate(at.getUTCDate() + 1);
  return at.toISOString();
}

const prefs = (): NotificationPrefs => ({
  categories: { share: "daily", comment: now, mention: now, chat: now, assigned: now, budget: now, approval: now, alert: now, script_run: now, connection_auth: now, review_queue: now, verification: "off", channel: now, message: now },
  delivery_available: true,
  inbox_retention_days: 90,
  daily_at: nextDaily(),
});

const ROLES = Array.from({ length: 10 }, (_, i) => `regional-operations-${i + 1}`);

const keys = (): MyAPIKey[] => [
  { name: "Spreadsheet on my laptop", roles: ["admin"], set_in: "portal", made_at: ago(83), last_used_at: ago(0.09) },
  { name: "Nightly copy to the archive", roles: ["archive"], own_roles: true, made_by_admin: true, set_in: "portal", made_at: ago(193), last_used_at: ago(1), expires_at: ago(-172) },
  { name: "Old test", roles: ["admin"], set_in: "portal", made_at: ago(660), use_known_since: ago(120), expires_at: ago(570), expired: true },
  { name: "Reports for the regions", roles: ROLES, own_roles: true, made_by_admin: true, set_in: "portal", made_at: ago(87), last_used_at: ago(85), expires_at: ago(-278) },
  { name: "Backup of the project files", roles: ["admin"], set_in: "file", last_used_at: ago(0.5) },
  { name: "Copies the order lines of every store to the planning sheet", roles: ["admin"], set_in: "portal", made_at: ago(4), expires_at: ago(-86) },
  { name: "Desktop assistant", roles: ["admin"], set_in: "portal", made_at: ago(30), last_used_at: ago(3) },
  { name: "Old laptop", roles: ["admin"], set_in: "portal", made_at: ago(48), unconfirmed: true },
  { name: "Q", roles: ["admin"], set_in: "portal", made_at: ago(0) },
];

const boxes = (): MailboxPasswordCard[] => [
  { source: "Supplier orders", username: "orders@example.com", host: "imap.example.com", enabled: false, set: false },
  { source: "Applications", username: "jobs@example.com", host: "imap.example.com", enabled: true, set: true, set_by: LISA, set_at: ago(50) },
];

const start = () => ({ prefs: prefs(), keys: keys(), boxes: boxes() });

export const mockOwn = start();
export const mockResetOwn = () => { Object.assign(mockOwn, start()); };
