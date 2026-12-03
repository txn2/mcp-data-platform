// The categories a notification is queued under (pkg/notification), each with
// the label a person reads it by. One list, so the Inbox and the admin
// delivery history name a category the same way and neither shows a raw key
// (#2876). notificationCategories.test.ts holds it to the Go constants.
export const NOTIFICATION_CATEGORIES: { value: string; label: string; plural: string }[] = [
  { value: "share", label: "Share", plural: "Shares" },
  { value: "comment", label: "Comment", plural: "Comments" },
  { value: "mention", label: "Mention", plural: "Mentions" },
  { value: "approval", label: "Approval", plural: "Approvals" },
  { value: "channel", label: "Channel", plural: "Channels" },
  { value: "review_queue", label: "Review queue", plural: "Review queues" },
  { value: "script_run", label: "Automation run", plural: "Automation runs" },
  { value: "connection_auth", label: "Connection", plural: "Connections" },
  { value: "verification", label: "Verification", plural: "Verifications" },
  { value: "account", label: "Account", plural: "Account" },
];

// categoryLabel is the label a category is shown by; a category this list
// does not know is shown as its key rather than as another category's name.
export function categoryLabel(category: string): string {
  return NOTIFICATION_CATEGORIES.find((c) => c.value === category)?.label ?? category;
}
