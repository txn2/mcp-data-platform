import { plural } from "@/lib/values";

/** Why the platform never connects somewhere by itself (#3525), by the server's name for it. */
export interface RefusedKind {
  reason: string;
  ranges: string[];
  names: string[];
}

export const KINDS: Record<string, { title: string; example: string; more?: string }> = {
  loopback: { title: "This computer itself", example: "127.0.0.1", more: "The name localhost too." },
  private: { title: "Your own network", example: "192.168.1.20" },
  cgnat: { title: "Shared networks of providers", example: "100.64.3.7", more: "Some private networks, such as Tailscale, use these too." },
  link_local: { title: "Addresses without a router, and the keys of cloud servers", example: "169.254.169.254", more: "Here cloud servers hand out their own keys." },
  multicast: { title: "Many computers at once", example: "224.0.0.1", more: "Also called multicast." },
  unspecified: { title: "An address of no computer", example: "0.0.0.0" },
  embedded_ipv4: { title: "Addresses that hide another address", example: "64:ff9b::a9fe:a9fe", more: "The address inside could be in your own network." },
  internal_hostname: { title: "Names inside a network", example: "db.cluster.local" },
};

const MOST = 2 ** 32;

export const sayAddresses = (n: number) => (n > MOST ? "a very large number of addresses" : plural(n, "address", "addresses"));

/** What is wrong with what was typed, where that is clear without asking. */
export function addressProblem(text: string): string {
  if (!text.trim()) return "Type an address or a website.";
  return /^[\da-f.:]+\/\d{1,3}$/i.test(text.trim()) ? "Type one address, not a range." : "";
}
