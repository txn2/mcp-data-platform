import type { Config } from "@/api/admin/hooks/connectionEditor";
import { asText, textOf } from "./config";

// When a stored secret has to be entered again, by the rule of the server
// (internal/admin/connsave/places.go). The form asks before the server has to:
// one that is kept goes only where it was saved for.

/** What changed about where the secrets go: the address, one more host, or how the way is protected. */
export type Elsewhere = "address" | "host" | "protection";

type Changed = (key: string, was: Config, now: Config) => Elsewhere | "";

interface Site {
  scheme: string;
  host: string;
  port: string;
}

const tidy = (host: string) => host.trim().toLowerCase().replace(/\.$/, "");
const PORTS: Record<string, string> = { https: "443", http: "80" };

/** The end of a sign-in address, as "/login", is at the connection's own. */
function siteOf(key: string, config: Config): Site | null {
  const text = textOf(config, key).trim();
  if (!text) return null;
  const own = ["base_url", "endpoint_url"].find((k) => textOf(config, k));
  if (key.startsWith("session_") && own && /^\/(?!\/)/.test(text)) return siteOf(own, config);
  const url = URL.canParse(text) ? new URL(text) : null;
  if (!url?.hostname) return { scheme: "", host: text, port: "" };
  const scheme = url.protocol.slice(0, -1);
  return { scheme, host: tidy(url.hostname), port: url.port || (PORTS[scheme] ?? "") };
}

const upgraded = (was: Site, now: Site) => was.scheme === "http" && now.scheme === "https" && (now.port === was.port || (was.port === "80" && now.port === "443"));

const address: Changed = (key, was, now) => {
  const [from, to] = [siteOf(key, was), siteOf(key, now)];
  // One that is taken away gets nothing anymore. A file store without an address is at Amazon.
  if (!to) return from && key === "endpoint" ? "address" : "";
  if (from?.host !== to.host) return "address";
  if (from.scheme !== to.scheme) return upgraded(from, to) ? "" : "protection";
  return from.port === to.port ? "" : "address";
};

const oneMoreHost: Changed = (key, was, now) => {
  const hosts = (config: Config) => (Array.isArray(config[key]) ? config[key] : []).map((h) => String(h).toLowerCase());
  return hosts(now).some((h) => !hosts(was).includes(h)) ? "host" : "";
};

/** A setting that protects the way, with its values from the weakest on. What is not among them counts as the last. */
const weaker = (...values: string[]): Changed => (key, was, now) => {
  const strength = ({ [key]: v }: Config) => { const at = values.indexOf(String(v ?? "").trim().toLowerCase()); return at < 0 ? values.length - 1 : at; };
  return strength(now) < strength(was) ? "protection" : "";
};

const DATABASE_PORT = "5432";
const portOf = (config: Config) => { const port = textOf(config, "port"); return "database" in config && (!port || port === "0") ? DATABASE_PORT : port; };

const PLACES: Record<string, Changed> = {
  host: (key, was, now) => (tidy(textOf(was, key)) === tidy(textOf(now, key)) ? "" : "address"),
  port: (_, was, now) => (portOf(was) === portOf(now) ? "" : "address"),
  base_url: address, endpoint_url: address, endpoint: address, oauth_token_url: address, session_login_url: address, session_logout_url: address,
  additional_hosts: oneMoreHost,
  ssl: weaker("false", "", "true"),
  ssl_verify: weaker("false", "true"),
  disable_ssl: weaker("true", "false"),
  sslmode: weaker("disable", "require", "verify-ca", "verify-full"),
  tls_ca_bundle_pem: (key, was, now) => (textOf(now, key).trim() && textOf(now, key).trim() !== textOf(was, key).trim() ? "protection" : ""),
};

/** Why the secrets would go to another place than the one they were saved for, or "". */
export function elsewhere(was: Config, now: Config): Elsewhere | "" {
  const found = Object.entries(PLACES).map(([key, changed]) => changed(key, was, now));
  return found.find((f) => f === "address") ?? found.find(Boolean) ?? "";
}

/** Where the settings send to, so that what the server asked for holds only as long as that stays. */
export const placeText = (config: Config): string => asText([...Object.keys(PLACES), "standalone"].map((k) => config[k] ?? null));

export const WHY_AGAIN: Record<Elsewhere, string> = {
  address: "The address changed. A stored value is only sent to the address it was saved for, so enter it again.",
  host: "Calls may go to one more host. A stored value is only sent where it was saved for, so enter it again.",
  protection: "The connection is less protected than before, or trusts another certificate. A stored value is only sent the way it was saved for, so enter it again.",
};
