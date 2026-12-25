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
    help: "It checks a call before it is sent, and can refuse it or hold it for approval. Example: refunds over $500",
    hint: "They check a call before it is sent. If one refuses, the call is refused. If none refuses and one asks for approval, the call waits.",
    does: "It checks", when: "before the call is sent",
    off: "While it is off, calls that it would refuse or hold go through.",
    deleted: "Calls that it would refuse or hold go through.",
  },
  transform: {
    one: "transform", many: "Transforms", icon: Replace, entry: "transform(call, result)",
    help: "It changes the answer before the person gets it. Example: hide phone numbers",
    hint: "They change the answer before the person gets it. They run from top to bottom, and each gets what the one before it made.",
    does: "It changes the answer of", when: "before the person gets it",
    off: "While it is off, people get the answers unchanged, also data that it would hide.",
    deleted: "People get the answers unchanged, also data that it would hide.",
  },
  watch: {
    one: "watch", many: "Watches", icon: Eye, entry: "main()",
    help: "It runs after a call has worked. Example: a message after a refund",
    hint: "They run after a call has worked. The call does not wait for them.",
    does: "It runs after", when: "if the call has worked. The call does not wait for it",
    off: "Calls that are made while it is off never start it, also after you turn it on again.",
    deleted: "It does not run after these calls any more.",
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

export const sayOperations = (operations?: string[] | null): string => (operations?.length ? someOf(operations) : "Every call");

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
  return `, only when ${conditions.length > 1 ? `${conditions.length} conditions are true` : sayCondition(first)}`;
}

/** The column or field without the way to it. */
export const lastPart = (field: string): string => field.slice(field.lastIndexOf(".") + 1);

export const sayProtected = (fields?: string[] | null): string => (fields?.length ? `Protects ${someOf(fields.map(lastPart), 1)}` : "Protects nothing");

/** The last 24 hours: "12 calls, 3 waited, 1 refused, 2 failures". */
export function sayLast({ stats, kind }: Pick<ConnectionHandler, "stats" | "kind">): string {
  const run = kind === "watch";
  if (!stats?.matched) return run ? "No runs" : "No calls";
  return [
    plural(stats.matched, run ? "run" : "call"),
    stats.held && `${sayCount(stats.held)} waited`,
    stats.denied && `${sayCount(stats.denied)} refused`,
    stats.errors && plural(stats.errors, "failure"),
  ].filter(Boolean).join(", ");
}

type Failing = Pick<ConnectionHandler, "kind" | "on_failure">;

/** What happens to the calls while it cannot run. */
export function sayCannot({ kind, on_failure }: Failing): string {
  if (kind === "watch") return "It starts nothing";
  if (kind === "transform") return on_failure === "original" ? "People get the answers unchanged" : "Each of these calls fails";
  return on_failure === "deny" ? "Each of these calls is refused" : "Each of these calls waits for an administrator";
}

/** What happened to the calls on which it failed. */
export function sayFailed({ kind, on_failure }: Failing): string {
  if (kind === "watch") return "";
  if (kind === "transform") return on_failure === "original" ? "People got the answers unchanged." : "These calls failed.";
  return on_failure === "deny" ? "These calls were refused." : "These calls wait for an administrator.";
}

type Part = [label: string, said: (h: ConnectionHandler, nameOf: (email: string) => string) => string];

const PARTS: Part[] = [
  ["On or off", (h) => (h.enabled ? "On" : "Off")],
  ["Calls", (h) => (h.operations?.length ? h.operations.join(", ") : "Every call")],
  ["Only when", (h) => h.conditions.map(sayCondition).join(", ") || "Always"],
  ["Whose calls", (h, nameOf) => listed([...(h.personas ?? []).map(sayPersona), ...(h.users ?? []).map(nameOf)]) || "Everyone"],
  ["What it counts", (h) => h.items_path || "Nothing"],
  ["Approval", (h) => (h.plan ? `Of a whole run, up to ${h.plan_margin ?? 0}% more` : "Of each call")],
  ["Protected fields", (h) => h.protected?.join(", ") || "None"],
  ["Longest time", (h) => plural(h.timeout_ms / 1000, "second")],
  ["While it cannot run", sayCannot],
  ["Values for the code", (h) => Object.entries(h.args ?? {}).map(([k, v]) => `${k}: ${typeof v === "string" ? v : JSON.stringify(v)}`).join(", ") || "None"],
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
