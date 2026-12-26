import { plural } from "@/lib/values";

/** Why the platform never connects somewhere by itself (#3525), by the server's name for it. */
export interface RefusedKind {
  reason: string;
  ranges: string[];
  names: string[];
}

export const KINDS: Record<string, { title: string; example: string; more?: string }> = {
  loopback: { title: "The server itself", example: "127.0.0.1", more: "Includes the name localhost." },
  private: { title: "Private networks", example: "192.168.1.20" },
  cgnat: { title: "Carrier-grade NAT", example: "100.64.3.7", more: "Also used by some private networks, such as Tailscale." },
  link_local: { title: "Link-local addresses and cloud metadata", example: "169.254.169.254", more: "Cloud servers provide their credentials here." },
  multicast: { title: "Multicast addresses", example: "224.0.0.1", more: "One address for many computers." },
  unspecified: { title: "Unspecified addresses", example: "0.0.0.0" },
  embedded_ipv4: { title: "Addresses that contain another address", example: "64:ff9b::a9fe:a9fe", more: "The contained address could be in your private network." },
  internal_hostname: { title: "Internal host names", example: "db.cluster.local" },
};

const MOST = 2 ** 32;

export const sayAddresses = (n: number) => (n > MOST ? "more than 1 billion addresses" : plural(n, "address", "addresses"));

/** What is wrong with what was typed, where that is clear without asking. */
export function addressProblem(text: string): string {
  if (!text.trim()) return "Enter an address or a website.";
  return /^[\da-f.:]+\/\d{1,3}$/i.test(text.trim()) ? "Enter a single address, not a range." : "";
}
