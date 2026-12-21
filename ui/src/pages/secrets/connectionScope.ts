import type { EffectiveConnection } from "@/api/admin/types";
import { PLATFORM_USES } from "./secretForm";

// Who a secret's value goes to (#3199): each name in its allowed connections,
// where that connection sends requests, and whether it is waiting for this
// secret. A person reads it before they enter a value somebody else scoped.

export interface ScopeRow {
  /** name is what the secret's allowed connections list. */
  name: string;
  /** connection is the connection under that name, "kind/name" to open it by; absent for a platform use, or a name no connection has. */
  connection?: { kind: string; name: string };
  /** addresses are the hosts that connection's credential is sent to. */
  addresses: string[];
  /** use is what the platform reads the secret for, for a name that is not a connection. */
  use?: string;
  /** waits is whether the connection sends this secret. */
  waits: boolean;
}

const text = (v: unknown) => (typeof v === "string" ? v.trim() : "");

/** addressKeys is the configuration key each kind keeps its address under. */
const addressKeys: Record<string, string> = {
  api: "base_url",
  graphql: "endpoint_url",
  mcp: "endpoint",
  s3: "endpoint",
  trino: "host",
  appdb: "host",
};

/** connectionAddresses is every host a connection's credential is sent to. An
 * api connection signs in to its additional hosts as well (#3130), and an s3
 * connection with no endpoint calls Amazon S3. */
export function connectionAddresses(c: Pick<EffectiveConnection, "kind" | "config">): string[] {
  const config = c.config ?? {};
  const address = text(config[addressKeys[c.kind] ?? ""]);
  const out = address ? [withPort(address, config.port)] : [];
  if (c.kind === "s3" && !address && c.config) out.push("Amazon S3");
  if (c.kind === "api" && Array.isArray(config.additional_hosts)) {
    out.push(...config.additional_hosts.map(text).filter(Boolean).map((h) => `https://${h}`));
  }
  return out;
}

const withPort = (address: string, port: unknown) =>
  typeof port === "number" || (typeof port === "string" && port !== "") ? `${address}:${port}` : address;

/** sendsAs is the name a connection's secrets are allowed under: an mcp
 * connection's connection_name when it sets one, and otherwise its own name
 * (internal/connsecretref.FilledFor). */
const sendsAs = (c: EffectiveConnection) => (c.kind === "mcp" && text(c.config?.connection_name)) || c.name;

/** scopeRows is one row for each allowed name, or for each connection when two
 * kinds share it. */
export function scopeRows(secret: string, allowed: string[], connections: EffectiveConnection[]): ScopeRow[] {
  return allowed.flatMap((name): ScopeRow[] => {
    const use = PLATFORM_USES.find((u) => u.name === name)?.label;
    if (use) return [{ name, use, addresses: [], waits: false }];
    const named = connections.filter((c) => sendsAs(c) === name);
    if (named.length === 0) return [{ name, addresses: [], waits: false }];
    return named.map((c) => ({
      name,
      connection: { kind: c.kind, name: c.name },
      addresses: connectionAddresses(c),
      waits: (c.waiting_for ?? []).includes(secret),
    }));
  });
}

const COUNTS = ["No", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine"];

/** nounOf is what the rows are: connections, uses the platform makes itself, or both. */
function nounOf(rows: ScopeRow[]): string {
  const plural = rows.length === 1 ? "" : "s";
  if (rows.every((r) => !r.use)) return `connection${plural}`;
  if (rows.every((r) => r.use)) return `platform use${plural}`;
  return "connections and platform uses";
}

/** mayUse is the sentence over the table: how many may use the value once it
 * is saved, and that somebody else may have chosen them. */
export function mayUse(rows: ScopeRow[], seed: boolean): string {
  const count = COUNTS[rows.length] ?? String(rows.length);
  const them = rows.length === 1 ? "it" : "them";
  const what = seed ? "this seed's codes" : "this value";
  return `${count} ${nounOf(rows)} may use ${what} once you save it. Check ${them} first: someone else may have chosen ${them}.`;
}
