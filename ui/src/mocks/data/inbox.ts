import type { AccessRequest } from "@/api/portal/hooks/accessRequests";
import type { NotificationItem } from "@/api/portal/hooks/notifications";
import { ago } from "./approvals";
import { ME } from "./feedback";
import { MOCKUPS } from "../isMockups";

// What reaches the Inbox of the demo's reader apart from conversations and
// approvals: requests for access and notifications.

const DAY = 24;

const ask = (id: string, hours: number, who: string, about: Pick<AccessRequest, "target_type" | "target_id" | "target_name">, more: Partial<AccessRequest> = {}): AccessRequest => ({
  id, ...about, requester_email: who, owner_email: ME, status: "pending", wanted: "viewer", created_at: ago(hours), expires_at: ago(hours - 14 * DAY), ...more,
});

export const mockAccessRequests: AccessRequest[] = [
  ask("ar-1", 1.5, "priya.patel@example.com", { target_type: "asset", target_id: "ast-001", target_name: "Q4 Revenue Dashboard" }, { message: "I am preparing the quarterly review and need the revenue figures.", wanted: "editor" }),
  ask("ar-2", 25, "carlos.rodriguez@example.com", { target_type: "collection", target_id: "col-001", target_name: "Q4 Performance Review" }),
  ask("ar-3", 49, "brian.taylor@example.com", { target_type: "asset", target_id: "ast-gone", target_name: "Returns by region" }, { gone: true, message: "Somebody sent me the link." }),
];
/** Only administrators can give these. */
export const mockPortalRequests: AccessRequest[] = [
  ask("ar-4", 4, "olivia.brooks@example.com", { target_type: "portal", target_id: "", target_name: "the portal" }, { wanted: "more", owner_email: "", message: "I took over the store reports from Brian and cannot see Automations." }),
  ask("ar-5", 30, "thomas.nguyen@example.com", { target_type: "section", target_id: "sites", target_name: "Sites" }, { owner_email: "" }),
];

type Notice = Partial<NotificationItem> & Pick<NotificationItem, "category" | "subject"> & { hours: number };

const fresh: Notice[] = [
  { hours: 0.2, category: "script_run", subject: "“Daily sales report” failed", excerpt: "It could not read the table sales.daily: the connection was refused. It tries again at 7:00.", link: "/portal/automations/script-001", unread: true },
  { hours: 1.5, category: "share", subject: "priya.patel@example.com requests edit access to Q4 Revenue Dashboard", actor: "priya.patel@example.com", item_title: "Q4 Revenue Dashboard", link: "/portal/feedback#waiting", unread: true },
  { hours: 5, category: "mention", subject: "david.park@example.com mentioned you on \"Q4 Revenue Dashboard\"", actor: "david.park@example.com", item_id: "thr-asset-1", item_title: "Q4 Revenue Dashboard", thread_id: "thr-asset-1", excerpt: "Can you confirm the wording before we publish?", link: "/portal/feedback#thread-thr-asset-1", unread: true },
  { hours: 7, category: "comment", subject: "lisa.chang@example.com asked about \"Q3 Regional Review\"", actor: "lisa.chang@example.com", item_id: "thr-week", item_title: "Q3 Regional Review", thread_id: "thr-week", excerpt: "Which week does this start with?", link: "/portal/feedback#thread-thr-week", unread: true },
  { hours: 9, category: "approval", subject: "Your request was approved: Put release 40 of “marketing” on production", actor: "marcus.johnson@example.com", excerpt: "Looks good. Please do it before noon.", link: "/portal/approvals/apr_mine_release", unread: true },
  { hours: 12, category: "message", subject: "Stock is low in 3 stores", automation: "store-stock-watch", excerpt: "Hamburg Altona, Kiel Mitte and Lübeck have fewer than 20 tents.", unread: true },
  { hours: 26, category: "mention", subject: "emily.watson@example.com mentioned you on \"Returns and Refunds Logic\"", actor: "emily.watson@example.com", item_id: "thr-kp-2", item_title: "Returns and Refunds Logic", thread_id: "thr-kp-2", excerpt: "Is a gift card a sale on the day it is bought?", link: "/portal/feedback#thread-thr-kp-2", unread: true },
  { hours: 28, category: "channel", subject: "The Sunday run is slow", channel: "store-news", excerpt: "We move half of it to Saturday night.", link: "https://chat.example.com/store-news", unread: true },
  { hours: 32, category: "share", subject: "lisa.chang@example.com shared the asset \"Q3 Revenue by Region\" with you", actor: "lisa.chang@example.com", item_title: "Q3 Revenue by Region", persona: "analyst", link: "/portal/assets/ast-004" },
  { hours: 60, category: "alert", subject: "The sales feed is 41 minutes behind", excerpt: "It normally arrives by 6:15.", link: "/portal/admin/events" },
  { hours: 75, category: "connection_auth", subject: "Sign in to crm again", excerpt: "The access of this connection expired. Automations that use it have stopped.", link: "/portal/admin/connections" },
  { hours: 100, category: "review_queue", subject: "6 insights are waiting for review", link: "/portal/knowledge#review" },
  { hours: 130, category: "verification", subject: "Revenue Definition should be checked again", item_title: "Revenue Definition", excerpt: "It has not been confirmed for 90 days.", link: "/portal/knowledge/pages/kp-seed-2" },
  { hours: 200, category: "account", subject: "Your sign-in key ends in 7 days", excerpt: "Make a new one before it stops working.", link: "/portal/settings" },
  { hours: 260, category: "share", subject: "marcus.johnson@example.com shared the collection \"Everything the stores need for the opening of the season, with all plans, lists and pictures\" with you", actor: "marcus.johnson@example.com", item_title: "Everything the stores need for the opening of the season, with all plans, lists and pictures", link: "/portal/collections/col-001" },
];

/** What the approved mockups show of budgets and goals (#3738). */
const forMockups: Notice[] = [
  { hours: 0.1, category: "budget", subject: "WEB-28 has used 100% of its hours budget", item_title: "Load the opening hours from the warehouse", excerpt: "2h 15m of 2h. Load the opening hours from the warehouse", link: "/portal/projects/prj_web/work/WEB-28", unread: true },
  { hours: 1, category: "budget", subject: "The epic Booking launch has used 80% of its hours budget", item_title: "Booking launch", excerpt: "32h of 40h, 8h left", link: "/portal/projects/prj_web/work/epics/kp_ep_booking", unread: true },
  { hours: 21, category: "budget", subject: "Customer survey has reached 100% of its goal for answers", item_title: "Customer survey", excerpt: "500 of 500", link: "/portal/projects/prj_survey" },
];

export const mockNotifications = (): NotificationItem[] => [
  ...[...(MOCKUPS ? forMockups : []), ...fresh].sort((a, b) => a.hours - b.hours).map(({ hours, ...n }, i) => ({ id: 7000 - i, kind: n.category, unread: false, received_at: ago(hours), ...n })),
  ...Array.from({ length: 40 }, (_, i) => ({
    id: 6900 - i, category: "script_run", kind: "script_run", subject: `“Weekly returns” ${i % 4 ? "is done" : "failed"}`, item_title: "Weekly returns", link: "/portal/automations/script-002", received_at: ago((9 + i * 2) * DAY), unread: false,
    excerpt: i % 4 ? undefined : "The table was locked. It ran again an hour later.",
  })),
];
