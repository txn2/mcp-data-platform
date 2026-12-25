// The DNS instructions filled in for a hostname (#3136) and the Domain
// addresses (#3137), as the mock answers them. The fill is a small copy of the
// server's, enough for the portal to show it: the zone is the last two labels.

const HOSTNAME = /^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/;

const DNS_TEXT = "For a name such as `docs.example.com`, create a **CNAME** to `edge.example.net`.\n\nFor a bare domain, create an **A** record to `203.0.113.10`.\n\nQuestions: it-help@example.com";
/** The instructions as they are saved. */
export const dns = { text: DNS_TEXT };

const state = { addresses: [] as string[] };

export const domainAddresses = () => [...state.addresses];
export const setDomainAddresses = (list: string[]) => {
  state.addresses = [...list];
};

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
