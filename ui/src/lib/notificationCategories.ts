// The categories a notification is queued under (pkg/notification), each with
// the label a person reads it by in their Inbox, and the plural the admin
// delivery history uses. One list, so neither shows a raw key
// (#2876). notificationCategories.test.ts holds it to the Go constants.
export const NOTIFICATION_CATEGORIES: { value: string; label: string; plural: string }[] = [
  // In the order Settings > Notifications lists them (#2906), Account last.
  { value: "share", label: "Shared with you", plural: "Shares" },
  { value: "comment", label: "Feedback", plural: "Feedback" },
  { value: "mention", label: "Mentions", plural: "Mentions" },
  { value: "chat", label: "Chats", plural: "Chats" },
  { value: "assigned", label: "Assigned to you", plural: "Assigned to you" },
  { value: "budget", label: "Budgets and goals", plural: "Budgets and goals" },
  { value: "approval", label: "Approvals", plural: "Approvals" },
  { value: "alert", label: "Alerts", plural: "Alerts" },
  { value: "script_run", label: "Automations", plural: "Automations" },
  { value: "connection_auth", label: "Connections", plural: "Connections" },
  { value: "review_queue", label: "Knowledge to review", plural: "Knowledge review" },
  { value: "verification", label: "Verification", plural: "Verification" },
  { value: "channel", label: "Channels", plural: "Channels" },
  { value: "message", label: "Messages and reports", plural: "Messages" },
  { value: "account", label: "Your account", plural: "Account" },
];

// categoryLabel is the label a category is shown by; a category this list
// does not know is shown as its key rather than as another category's name.
export function categoryLabel(category: string): string {
  return NOTIFICATION_CATEGORIES.find((c) => c.value === category)?.label ?? category;
}
