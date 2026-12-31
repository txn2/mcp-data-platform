import type { DnsRecord, Domain, DomainKind, DomainState } from "@/api/sites/domains";
import { listed } from "@/lib/peopleWords";
import { plural, sayDate } from "@/lib/values";

// How a domain stands, in the same words for the owner of a site (#3397) and
// for administrators (#3453).

export const sayDay = (at?: string) => (at ? sayDate(new Date(at)) : "");

export type Tone = "ok" | "warn" | "error" | "plain";
interface Said {
  tone: Tone;
  /** In a list. */
  short: string;
  /** On its own. */
  text: string;
}

const inDays = (s: DomainState) => (s.days_left === undefined ? "soon" : s.days_left <= 0 ? "today" : `in ${plural(s.days_left, "day")}`);
const until = (s: DomainState) => (s.certificate_until ? ` The certificate is valid until ${sayDay(s.certificate_until)}.` : "");

export const KIND_WORDS: Record<DomainKind, string> = {
  expired: "Certificate has expired",
  routing_failed: "Setup failed",
  private_address: "Points to a private address",
  other_server: "Points to another server",
  no_record: "DNS record is missing",
  not_checked: "Not checked yet",
  no_certificate: "Certificate is missing",
  expiring: "Certificate expires soon",
  ok: "Works",
};

const LONGER: Record<DomainKind, (s: DomainState) => [Tone, string]> = {
  expired: () => ["error", "The certificate has expired. Browsers warn visitors before they open the website."],
  routing_failed: () => ["error", "The domain could not be set up."],
  private_address: () => ["warn", "The domain points to a private address."],
  other_server: () => ["warn", "Setup is not finished: the DNS record is wrong."],
  no_record: () => ["warn", "Setup is not finished: the DNS record is missing."],
  not_checked: () => ["plain", "Setup is not finished: the domain has not been checked yet."],
  no_certificate: () => ["warn", "Setup is not finished: the certificate is missing."],
  expiring: (s) => ["warn", `Works, but the certificate expires ${inDays(s)}.`],
  ok: (s) => ["ok", `Works.${until(s)}`],
};

/** A domain that the script that connects domains says is not ready yet. */
const WAITING: Partial<Record<DomainKind, Said>> = {
  no_certificate: { tone: "warn", short: "Not ready yet", text: "Setup is not finished: the domain is not ready yet." },
  routing_failed: { tone: "error", short: "Not ready for over an hour", text: "The domain has not been ready for over an hour." },
};

export function sayDomain(s: DomainState): Said {
  const waiting = s.waiting_since && WAITING[s.kind];
  if (waiting) return waiting;
  const [tone, text] = LONGER[s.kind](s);
  return { tone, text, short: s.kind === "expiring" ? `Certificate expires ${inDays(s)}` : KIND_WORDS[s.kind] };
}

/** The kinds that have steps left before the domain opens for the first time. */
export const inSetup = (s: DomainState) => ["private_address", "other_server", "no_record", "not_checked", "no_certificate"].includes(s.kind);
/** The record is what is missing, or was not looked for yet. */
export const wantsRecord = (s: DomainState) => inSetup(s) && s.kind !== "no_certificate";

/** The name in full: "www.example.org" for "www" in example.org. */
export const fullName = (r: DnsRecord) => (r.name === "@" ? r.zone : `${r.name}.${r.zone}`);

export const sayRecord = (r: DnsRecord) => `${r.type} ${fullName(r)} ${r.value}`;

/** What the owner of a site sends to the person who manages the domains. */
export function messageFor(d: Domain): string {
  const records = d.records ?? [];
  const lines = records.flatMap((r) => ["", `Type: ${r.type}`, `Name: ${r.name} (in full: ${fullName(r)})`, `Value: ${r.value}`]);
  return [
    `Please create ${records.length === 1 ? "this DNS record" : "these DNS records"}, so that ${d.hostname} opens our website:`,
    ...lines,
    "",
    `If there are other A, AAAA or CNAME records for ${d.hostname}, please remove them.`,
    "Please let me know when it is done.",
  ].join("\n");
}

/** What people find who type the domain. */
export function sayOpens(d: Domain & { public?: boolean }): string {
  if (d.mode === "redirect") return `Visitors are redirected to ${d.redirects_to ?? `the main domain of ${d.environment}`}`;
  return `Opens ${d.environment}. ${d.public ? "Visible to anyone." : "Sign-in required."}`;
}

/** "a and b redirect", with the verb that fits. */
export const redirecting = (hosts: string[], to = "") => `${hosts.length > 3 ? plural(hosts.length, "domain") : listed(hosts)} ${hosts.length === 1 ? "redirects" : "redirect"}${to}`;
