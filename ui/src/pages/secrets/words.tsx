import type { Named, SecretDetails, SecretRow, SecretState, SecretUse } from "@/api/admin/hooks/secrets";
import { Status } from "@/components/ui/status";
import { Gap, When } from "@/components/ui/values";
import { listed } from "@/lib/peopleWords";
import type { Tone } from "@/lib/status";
import { plural, sayCount, sayDate, sayTimeTo, sayWhen } from "@/lib/values";

/** What the platform itself does with a secret, kept among the connections. */
export const USES: Record<string, { label: string; about: string }> = {
  application_identity: { label: "Sign-in to applications", about: "The portal signs in with it at the sign-in system of an application" },
  bot_check: { label: "Bot checks of endpoints", about: "The portal sends it to Turnstile or hCaptcha to check visitors" },
  script_token: { label: "Tokens signed by automations", about: "Automations sign with it. It is not sent" },
};
export const sentTo = (name: string) => USES[name]?.label ?? name;

/** Only the platform uses it, so no request names it. */
export const noRequests = (s: Pick<SecretRow, "allow_connections">) => s.allow_connections.length > 0 && s.allow_connections.every((n) => USES[n]);

const WORDS: Record<SecretState, { word: string; tone: Tone }> = {
  not_stored: { word: "Not stored", tone: "bad" },
  waiting: { word: "Waiting", tone: "bad" },
  refused: { word: "Refused", tone: "bad" },
  cannot_use: { word: "Cannot be used", tone: "bad" },
  ran_out: { word: "Has run out", tone: "bad" },
  runs_out_soon: { word: "Runs out", tone: "warn" },
  not_used: { word: "Not used", tone: "off" },
  works: { word: "Works", tone: "ok" },
};
/** "Runs out in 19 days" while the server says that the end is near. */
const runsOut = (day: string) => `Runs out ${sayTimeTo(endOf(day))}`;
export const wordOf = (s: Pick<SecretRow, "state" | "value_ends_on">) =>
  s.state === "runs_out_soon" ? { ...WORDS[s.state], word: runsOut(s.value_ends_on!) } : WORDS[s.state];

/** "acme-shop, crm and 4 more" */
export const sayNamed = ({ names, total }: Named): string => (total > names.length ? `${names.join(", ")} and ${sayCount(total - names.length)} more` : listed(names));
export const doNot = (n: number) => (n === 1 ? "does" : "do");

const noun = (s: Pick<SecretRow, "kind">) => (s.kind === "totp" ? "setup key" : "value");
/** "Enter the value" for one that has none, "Replace the setup key" for one that has. */
export const valueAct = (s: Pick<SecretRow, "kind" | "waiting">) => `${s.waiting ? "Enter" : "Replace"} the ${noun(s)}`;
export const valueNoun = noun;

const Small = ({ children }: { children: React.ReactNode }) => <span className="block truncate text-xs text-muted-foreground">{children}</span>;

/** The last moment of the last day that a value works. */
export const endOf = (day: string) => new Date(`${day}T23:59:59`);

/** What a row says under a state that is not good news. */
function why(s: SecretRow): string {
  switch (s.state) {
    case "not_stored": return s.used_by.total ? `${s.used_by.names[0]} needs it` : "";
    case "waiting": return s.used_by.total ? `${s.used_by.names[0]} needs it` : "Nothing uses it yet";
    case "refused": return `${sayNamed(s.refused_by)} ${doNot(s.refused_by.total)} not work`;
    case "cannot_use": return `by ${sayNamed(s.cannot_use)}`;
    default: return "";
  }
}

/** The day its value ran out or will, while that is what its state is about. */
export const endText = (s: Pick<SecretRow, "state" | "value_ends_on">): string => (s.state === "ran_out" || s.state === "runs_out_soon" ? sayDate(endOf(s.value_ends_on!)) : "");

const TROUBLE: SecretState[] = ["not_stored", "waiting", "refused", "cannot_use", "ran_out", "runs_out_soon"];

/** How its value stands, or when it was entered. */
export function Value({ s }: { s: SecretRow }) {
  if (TROUBLE.includes(s.state)) return <span className="block min-w-0"><Status {...wordOf(s)} /><Small>{endText(s) || why(s)}</Small></span>;
  if (!s.value_set_at) return <Gap kind="unknown" why="It was entered before the platform kept the day." />;
  return <span>{s.kind === "totp" ? "Codes, entered " : "Entered "}<When at={s.value_set_at} /></span>;
}

/** The same on a phone, in one line. */
export const Trouble = ({ s }: { s: SecretRow }) => (TROUBLE.includes(s.state) ? <Status {...wordOf(s)} why={why(s) || undefined} /> : null);

export const valueText = (s: SecretRow) => {
  if (TROUBLE.includes(s.state)) return wordOf(s).word;
  return s.value_set_at ? `Entered ${sayWhen(new Date(s.value_set_at))}` : "Not known";
};

/** "2 connections, 1 automation" */
export function sayUses({ used_by: u }: SecretRow): string {
  const said = [
    u.connections && plural(u.connections, "connection"), u.automations && plural(u.automations, "automation"),
    u.applications && plural(u.applications, "application"), u.bot_checks && plural(u.bot_checks, "bot check"),
  ].filter(Boolean);
  return said.join(", ") || "Nothing";
}

export const lastUsedText = (s: SecretRow) => {
  if (s.last_used_at) return `Used ${sayWhen(new Date(s.last_used_at))}`;
  return neverUsed(s) ? "Never used" : "Last use not known";
};
const neverUsed = (s: SecretRow) => s.state === "not_stored" || Boolean(s.use_known_since && s.created_at >= s.use_known_since);

export function LastUsed({ s }: { s: SecretRow }) {
  if (s.last_used_at) return <When at={s.last_used_at} />;
  return neverUsed(s) ? <Gap kind="never" /> : <Gap kind="unknown" why="Uses are recorded since this version of the platform. It was not used since then." />;
}

/** What it is, in one line under its name. */
export function under(s: SecretRow): string {
  if (s.state === "not_stored") return "Nobody has saved it";
  if (s.application) return `Belongs to the application ${s.application}${s.people ? `. ${plural(s.people, "person has", "people have")} saved their own` : ""}`;
  return s.description || "Nobody wrote what it is";
}

export const KINDS: Record<SecretUse["kind"], string> = { connection: "Connection", automation: "Automation", application: "Application", bot_check: "Bot check" };

/** What still cannot use it after a change, or that the change counts now. */
export const afterwards = (now: SecretDetails, done: string): string =>
  now.cannot_use.total > 0 ? `${done} ${sayNamed(now.cannot_use)} cannot use it.` : `${done} It counts from the next request.`;

/** A page of the portal as the server writes it, without the portal's base. */
export const pathOf = (href: string) => href.replace(/^\/portal(?=\/)/, "");
export const LIST = "/admin/secrets";
export const pageOf = (name: string) => `${LIST}/${encodeURIComponent(name)}`;
