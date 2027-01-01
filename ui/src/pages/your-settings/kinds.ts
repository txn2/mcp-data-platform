import { EMAIL_CATEGORIES, type EmailCategory, type NotificationMode } from "@/api/portal/hooks/notifications";

export const MODES: { value: NotificationMode; label: string }[] = [
  { value: "immediate", label: "Immediately" },
  { value: "daily", label: "Daily summary" },
  { value: "off", label: "No email" },
];

export const modeWord = (mode?: NotificationMode) => MODES.find((m) => m.value === mode)?.label;

interface Kind {
  id: EmailCategory;
  name: string;
  what: string;
}

/** Every kind a person chooses for, in the groups of the page. */
export const KINDS: { title: string; kinds: Kind[] }[] = [
  {
    title: "Your work",
    kinds: [
      { id: "share", name: "Shares", what: "Someone shares an item with you." },
      { id: "mention", name: "Mentions", what: "Someone mentions you with @." },
      { id: "chat", name: "Chats", what: "Someone writes in a chat you are alerted about, and you have not read it." },
      { id: "assigned", name: "Assigned to you", what: "Someone assigns a work item to you." },
      { id: "comment", name: "Feedback", what: "New replies, status changes and requests to confirm a fix, in feedback on your items, items shared with you, or conversations you take part in." },
      { id: "budget", name: "Budgets and goals", what: "A project you lead, or a work item or epic that is yours, reaches a percentage of its budget or goal." },
      { id: "approval", name: "Approvals", what: "A request needs your decision or is overdue, or your own request is decided." },
      { id: "message", name: "Messages", what: "A person or an automation sends you a message or report." },
    ],
  },
  {
    title: "Items you manage",
    kinds: [
      { id: "script_run", name: "Automations", what: "Your automation fails, recovers, or uses a library that is no longer trusted." },
      { id: "connection_auth", name: "Connections", what: "A connection needs a new sign-in." },
      { id: "verification", name: "Verification", what: "The verification of an asset you own or verified expires within a week." },
    ],
  },
  {
    title: "If an administrator added you as a recipient",
    kinds: [
      { id: "alert", name: "Alerts", what: "A problem needs attention, for example with storage, a webhook or a database." },
      { id: "review_queue", name: "Knowledge review", what: "Insights have been waiting for review for too long." },
      { id: "channel", name: "Channels", what: "A message is posted to a channel that sends email to your address." },
    ],
  },
];

export const ACCOUNT_KIND = "Changes to your sign-in, for example a new address. These emails cannot be turned off.";

type Modes = Record<EmailCategory, NotificationMode>;

/** The choice that every kind has, unless they differ. */
export function sharedMode(modes: Modes): NotificationMode | undefined {
  const [first, ...others] = new Set(EMAIL_CATEGORIES.map((c) => modes[c]));
  return others.length === 0 ? first : undefined;
}

export const allSet = (mode: NotificationMode) => Object.fromEntries(EMAIL_CATEGORIES.map((c) => [c, mode])) as Modes;
