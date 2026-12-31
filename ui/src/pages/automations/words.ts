import { ArrowRightLeft, CalendarClock, Database, Eye, FolderKanban, Globe, Plug, ShieldCheck, TextCursorInput, Webhook, type LucideIcon } from "lucide-react";

import type { WrittenFile } from "@/api/automations/one";
import type { HandlerType, StartedBy } from "@/api/automations/types";
import { readCron } from "@/lib/scheduleCron";
import { homeZone } from "@/lib/fieldTime";
import { clockOf, cronWords } from "@/lib/scheduleWords";

// The words the pages of automations share.

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** What people call it. The name in code stands in for one that has no other. */
export const titleOf = (a: { name: string; display_name?: string }): string => a.display_name || a.name;

export const quoted = (text: string, most = 60): string => `“${text.length > most ? `${text.slice(0, most - 1)}…` : text}”`;

/** What can start an automation, and when it does. */
export const HANDLER: Record<HandlerType, { name: string; help: string; when: string; icon: LucideIcon }> = {
  schedule: { name: "Schedule", help: "At fixed times", when: "On a schedule", icon: CalendarClock },
  form: { name: "Form", help: "When someone opens or sends a form", when: "When a form is sent", icon: TextCursorInput },
  endpoint: { name: "Endpoint", help: "When its address is called", when: "When its address is called", icon: Globe },
  webhook: { name: "Webhook", help: "When another system sends an event", when: "When a webhook event arrives", icon: Webhook },
  data: { name: "Data event", help: "When a file gets a new version", when: "When a file gets a new version", icon: Database },
  project: { name: "Project event", help: "When something happens in a project", when: "When something happens in a project", icon: FolderKanban },
  policy: { name: "Policy", help: "Before a call on a connection. It can stop the call", when: "Before calls on a connection", icon: ShieldCheck },
  transform: { name: "Transform", help: "After a call on a connection. It changes the answer", when: "After calls on a connection, to change the answer", icon: ArrowRightLeft },
  watch: { name: "Watch", help: "After a successful call on a connection", when: "After calls on a connection", icon: Eye },
  integration: { name: "Integration", help: "For a task of the portal, set in Settings", when: "For an integration of the portal", icon: Plug },
};

export const TYPES = Object.keys(HANDLER) as HandlerType[];

export const STARTED_BY: Record<StartedBy, string> = {
  schedule: "Schedule",
  event: "Webhook",
  data: "Data event",
  project: "Project event",
  watch: "Watch",
  integration: "Integration",
  portal: "By hand",
  tool: "AI assistant",
  approval: "Approval",
};

/** "Mondays at 7:00 AM", with the clock it goes by where that is not the reader's. */
export function saySchedule({ cron_spec, timezone }: { cron_spec: string; timezone: string }): string {
  const read = readCron(cron_spec, { lastDay: true });
  if ("error" in read) return cron_spec;
  return timezone && timezone !== homeZone() && !("every" in read) ? `${cronWords(read)}, ${clockOf(timezone)}` : cronWords(read);
}

const TASKS: Record<string, string> = { site_routing: "Site routing" };
/** The task of the portal that an integration does. */
export const sayTask = (task = ""): string => TASKS[task] ?? task.replace(/_/g, " ").replace(/^./, (c) => c.toUpperCase());

/** What it is called in code and links. The server makes the same. */
export const slugOf = (name: string): string =>
  name.toLowerCase().normalize("NFD").replace(/\p{M}/gu, "").replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 128);

export const OWNERS_ONLY = "Only the owner or an administrator can do this";
export const DROPPED = "The connection was lost. Try again.";

/** Why something did not work, for the end of a sentence that says what. */
export const whyNot = (error: unknown): string => {
  const { status, message } = (error ?? {}) as { status?: number; message?: string };
  return status === undefined || !message ? DROPPED : `${message.charAt(0).toUpperCase()}${message.slice(1)}${/[.!?]$/.test(message) ? "" : "."}`;
};

const FILE_PAGES: Record<WrittenFile["kind"], string> = { asset: "/assets", resource: "/resources", collection: "/collections" };

/** The page of something that a run wrote. */
export const fileAddress = ({ kind, id }: Pick<WrittenFile, "kind" | "id">): string => `${FILE_PAGES[kind]}/${encodeURIComponent(id)}`;

/** A name inside a sentence, where the reader is "you". */
export const inText = (name: string) => (name === "You" ? "you" : name);
