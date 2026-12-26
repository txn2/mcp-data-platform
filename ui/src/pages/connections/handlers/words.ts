import { Eye, Replace, ShieldCheck, type LucideIcon } from "lucide-react";

import type { CallCondition, CallHandlerKind, ConnectionHandler } from "@/api/admin/hooks/connectionHandlers";
import { listed } from "@/lib/peopleWords";
import { plural, sayCount } from "@/lib/values";
import { toAutomation } from "@/pages/automations/routes";

// What the pages call the handlers of a connection (#3463).

interface KindWords {
  one: string;
  many: string;
  icon: LucideIcon;
  /** In the menu that adds one. */
  help: string;
  /** Above its group. */
  hint: string;
  /** The function that the code needs. */
  entry: string;
  /** "It checks every call …" */
  does: string;
  when: string;
  /** While it is off. */
  off: string;
  deleted: string;
}

export const HANDLER_KINDS: Record<CallHandlerKind, KindWords> = {
  policy: {
    one: "policy", many: "Policies", icon: ShieldCheck, entry: "decide(call)",
    help: "Checks a call before it is sent, and can reject it or hold it for approval. Example: refunds over $500",
    hint: "Policies check a call before it is sent. If one policy rejects the call, it is not sent. If a policy requires approval, the call waits.",
    does: "Checks", when: "before the call is sent",
    off: "While it is off, calls that it would reject or hold are sent.",
    deleted: "Calls that it would reject or hold are sent.",
  },
  transform: {
    one: "transform", many: "Transforms", icon: Replace, entry: "transform(call, result)",
    help: "Changes the response before the person receives it. Example: hide phone numbers",
    hint: "Transforms change the response before the person receives it. They run from top to bottom. Each one receives the result of the previous one.",
    does: "Changes the response of", when: "before the person receives it",
    off: "While it is off, people receive the original response, including data that it would hide.",
    deleted: "People receive the original response, including data that it would hide.",
  },
  watch: {
    one: "watch", many: "Watches", icon: Eye, entry: "main()",
    help: "Runs after a successful call. Example: a message after a refund",
    hint: "Watches run after a successful call. They do not delay the call.",
    does: "Runs after", when: "if the call is successful. It does not delay the call",
    off: "Calls made while it is off do not start it, even after you turn it on again.",
    deleted: "It no longer runs after these calls.",
  },
};

export const KIND_ORDER: CallHandlerKind[] = ["policy", "transform", "watch"];

/** The name that a person reads for the automation behind a handler. */
export const automationName = ({ automation, name }: Pick<ConnectionHandler, "automation" | "name">): string => automation.display_name || automation.name || name;

/** "createRefund, getOrder and 3 others" */
export function someOf(names: string[], few = 2): string {
  if (names.length <= few + 1) return listed(names);
  return `${names.slice(0, few).join(", ")} and ${sayCount(names.length - few)} others`;
}

export const sayOperations = (operations?: string[] | null): string => (operations?.length ? someOf(operations) : "All calls");

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
export const sayPersona = (persona: string): string => `persona “${persona}”`;

/** Whose calls: "Everyone", "Persona “support” and Jordan Lee". */
export function sayWho({ personas, users }: Pick<ConnectionHandler, "personas" | "users">, nameOf: (email: string) => string): string {
  const all = [...(personas ?? []).map(sayPersona), ...(users ?? []).map(nameOf)];
  return all.length ? capital(someOf(all)) : "Everyone";
}

export const sayCondition = ({ name, equals }: CallCondition): string => `${name} is ${equals}`;

/** ", only when currency is USD" */
export function sayConditions(conditions: CallCondition[]): string {
  const [first] = conditions;
  if (!first) return "";
  return `, only when ${conditions.length > 1 ? `${conditions.length} conditions are met` : sayCondition(first)}`;
}

/** The column or field without the way to it. */
export const lastPart = (field: string): string => field.slice(field.lastIndexOf(".") + 1);

export const sayProtected = (fields?: string[] | null): string => (fields?.length ? `Protects ${someOf(fields.map(lastPart), 1)}` : "No protected fields");

/** The last 24 hours: "12 calls, 3 waited, 1 rejected, 2 failures". */
export function sayLast({ stats, kind }: Pick<ConnectionHandler, "stats" | "kind">): string {
  const run = kind === "watch";
  if (!stats?.matched) return run ? "No runs" : "No calls";
  return [
    plural(stats.matched, run ? "run" : "call"),
    stats.held && `${sayCount(stats.held)} waited`,
    stats.denied && `${sayCount(stats.denied)} rejected`,
    stats.errors && plural(stats.errors, "failure"),
  ].filter(Boolean).join(", ");
}

type Failing = Pick<ConnectionHandler, "kind" | "on_failure">;

/** What happens to the calls while it cannot run. */
export function sayCannot({ kind, on_failure }: Failing): string {
  if (kind === "watch") return "No run is started";
  if (kind === "transform") return on_failure === "original" ? "The original responses are returned" : "These calls fail";
  return on_failure === "deny" ? "These calls are rejected" : "These calls wait for an administrator";
}

/** What happened to the calls on which it failed. */
export function sayFailed({ kind, on_failure }: Failing): string {
  if (kind === "watch") return "";
  if (kind === "transform") return on_failure === "original" ? "The original responses were returned." : "These calls failed.";
  return on_failure === "deny" ? "These calls were rejected." : "These calls wait for an administrator.";
}

type Part = [label: string, said: (h: ConnectionHandler, nameOf: (email: string) => string) => string];

const PARTS: Part[] = [
  ["Status", (h) => (h.enabled ? "On" : "Off")],
  ["Calls", (h) => (h.operations?.length ? h.operations.join(", ") : "All calls")],
  ["Conditions", (h) => h.conditions.map(sayCondition).join(", ") || "None"],
  ["People", (h, nameOf) => listed([...(h.personas ?? []).map(sayPersona), ...(h.users ?? []).map(nameOf)]) || "Everyone"],
  ["Count", (h) => h.items_path || "None"],
  ["Approval", (h) => (h.plan ? `Whole run, up to ${h.plan_margin ?? 0}% more` : "Each call")],
  ["Protected fields", (h) => h.protected?.join(", ") || "None"],
  ["Timeout", (h) => plural(h.timeout_ms / 1000, "second")],
  ["If the code fails", sayCannot],
  ["Parameters", (h) => Object.entries(h.args ?? {}).map(([k, v]) => `${k}: ${typeof v === "string" ? v : JSON.stringify(v)}`).join(", ") || "None"],
];

/** What somebody else changed in a handler. */
export const whatChanged = (was: ConnectionHandler, now: ConnectionHandler, nameOf: (email: string) => string) =>
  PARTS.filter(([, said]) => said(was, nameOf) !== said(now, nameOf)).map(([label, said]) => ({ label, theirs: said(now, nameOf) }));

/** Where its calls or its runs are listed. */
export const activityOf = (h: ConnectionHandler, connection: string): string =>
  h.kind === "watch" ? toAutomation(h.script_id, "runs") : `/admin/calls?${new URLSearchParams({ "f.connection": connection })}`;

/** Which version runs, and which one waits. */
export const versionsOf = (h: ConnectionHandler) => ({ runs: h.running_version ?? 0, newest: Math.max(h.automation.version, h.waiting_version ?? 0) });

export const isOnOthers = (h: ConnectionHandler): boolean => h.connection.includes("*");
