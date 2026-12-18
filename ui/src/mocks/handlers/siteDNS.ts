import { http, HttpResponse } from "msw";

// The DNS instructions filled in for a hostname (#3136) and the Domain
// addresses (#3137), as the mock answers them. The fill is a small copy of the
// server's, enough for the portal to show it: the zone is the last two labels.

const HOSTNAME = /^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/;

const state = { addresses: [] as string[] };

export const domainAddresses = () => [...state.addresses];
export const setDomainAddresses = (list: string[]) => {
  state.addresses = [...list];
};
export const resetSiteDNS = () => {
  state.addresses = [];
};

/** An address the mock has no account for: example.org, as the Share dialog's note shows (#3139). */
export const signedIn = (email: string) => !email.toLowerCase().endsWith("@example.org");

/** fillDNS is the text filled in for hostname, and the prompt once it is one. */
export function fillDNS(text: string, hostname: string, addresses: string[] = state.addresses): { dns_instructions?: string; dns_prompt?: string } {
  if (!text.trim()) return {};
  const host = hostname.trim().toLowerCase().replace(/\.$/, "");
  const valid = HOSTNAME.test(host);
  const zone = valid ? host.split(".").slice(-2).join(".") : "your domain";
  const name = !valid ? "the name" : host === zone ? "@" : host.slice(0, -zone.length - 1);
  const domain = valid ? host : "the domain you add";
  const v4 = addresses.find((a) => !a.includes(":")) ?? "(no IPv4 address saved)";
  const v6 = addresses.find((a) => a.includes(":")) ?? "(no IPv6 address saved)";
  const fills: Record<string, string> = { domain, zone, name, www: `www.${domain}`, address4: v4, address6: v6 };
  const filled = text.replace(/\{\{(domain|zone|name|www|address4|address6)\}\}/g, (_: string, k: string) => fills[k] ?? "");
  if (!valid) return { dns_instructions: filled };
  return { dns_instructions: filled, dns_prompt: `In the DNS zone ${zone}, set up ${domain}.\n\nInstructions from our website host:\n\n${filled}` };
}

/** domainDNS is the instructions filled in for each domain whose certificate is not issued yet, as a site's managers read them. */
export function domainDNS(text: string, domains: { hostname: string; certificate?: { state: string } }[]): Record<string, { dns_instructions?: string; dns_prompt?: string }> {
  const out: Record<string, { dns_instructions?: string; dns_prompt?: string }> = {};
  for (const d of domains) {
    const state = d.certificate?.state;
    if (state !== "issued" && state !== "expiring") out[d.hostname] = fillDNS(text, d.hostname);
  }
  return out;
}

export function siteDNSHandlers(text: () => string) {
  return [
    http.get("/api/v1/portal/sites/:site/dns-instructions", ({ request }) =>
      HttpResponse.json(fillDNS(text(), new URL(request.url).searchParams.get("hostname") ?? "")),
    ),
    http.post("/api/v1/admin/sites/dns-instructions", async ({ request }) => {
      const b = (await request.json()) as { hostname: string; text?: string; domain_addresses?: string[] };
      return HttpResponse.json(fillDNS(b.text ?? text(), b.hostname, b.domain_addresses ?? state.addresses));
    }),
  ];
}
