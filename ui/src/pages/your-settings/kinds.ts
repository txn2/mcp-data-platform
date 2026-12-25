import { EMAIL_CATEGORIES, type EmailCategory, type NotificationMode } from "@/api/portal/hooks/notifications";

export const MODES: { value: NotificationMode; label: string }[] = [
  { value: "immediate", label: "At once" },
  { value: "daily", label: "Once a day" },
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
    title: "You and your work",
    kinds: [
      { id: "share", name: "Shares", what: "Someone shares something with you." },
      { id: "mention", name: "Mentions", what: "Someone names you with @." },
      { id: "comment", name: "Feedback", what: "Someone writes, changes the status or asks for a check in feedback on something that you own, that is shared with you, or where you took part." },
      { id: "approval", name: "Approvals", what: "A request waits for your answer, or for too long, or yours is answered." },
      { id: "message", name: "Messages", what: "A person or an automation sends you a message or a report." },
    ],
  },
  {
    title: "Things you look after",
    kinds: [
      { id: "script_run", name: "Automations", what: "A run of your automation fails or works again, or it uses a library that is no longer trusted." },
      { id: "connection_auth", name: "Connections", what: "You have to sign in to a connection again, or nobody did for one that an administrator named you for." },
      { id: "verification", name: "Verification", what: "The “Verified” mark on an asset that you own or checked ends within a week." },
    ],
  },
  {
    title: "Only if an administrator chose you",
    kinds: [
      { id: "alert", name: "Alerts", what: "Something needs attention, for example storage, a webhook or a database." },
      { id: "review_queue", name: "Knowledge review", what: "Suggested knowledge has waited too long for a review." },
      { id: "channel", name: "Channels", what: "Someone writes to a channel that sends email to your address." },
    ],
  },
];

export const ACCOUNT_KIND = "Changes to how you sign in, for example a new address. These emails cannot be turned off, so that you notice a change you did not ask for.";

type Modes = Record<EmailCategory, NotificationMode>;

/** The choice that every kind has, unless they differ. */
export function sharedMode(modes: Modes): NotificationMode | undefined {
  const [first, ...others] = new Set(EMAIL_CATEGORIES.map((c) => modes[c]));
  return others.length === 0 ? first : undefined;
}

export const allSet = (mode: NotificationMode) => Object.fromEntries(EMAIL_CATEGORIES.map((c) => [c, mode])) as Modes;
