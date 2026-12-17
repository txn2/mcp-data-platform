import { useId } from "react";
import { Plus, Trash2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { cn } from "@/lib/utils";
import { update } from "./fields";

// The most hosts a connection may list besides its base URL's (#3130).
export const MAX_ADDITIONAL_HOSTS = 10;

// AdditionalHosts edits an API connection's additional_hosts (#3130): other
// hosts of the same vendor that accept the connection's sign-in. Each row is
// one exact hostname; what is wrong with one is said under it, in the words
// the platform refuses it with when the connection is saved.
export function AdditionalHosts({
  config,
  onChange,
}: {
  config: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
}) {
  const id = useId();
  const hosts = asHosts(config.additional_hosts);
  const base = baseHost(config.base_url);
  const set = (next: string[]) =>
    onChange(update(config, "additional_hosts", next.length > 0 ? next : undefined));

  return (
    <div className="space-y-1.5" role="group" aria-labelledby={`${id}-label`}>
      <Label id={`${id}-label`} className="text-xs">
        Additional hosts
      </Label>
      <p className="text-xs text-muted-foreground">
        Other hosts of the same vendor that accept this connection&apos;s
        sign-in. A call may name one of them in a full URL; its authentication
        is sent there too. Exact hostnames, https only, up to{" "}
        {MAX_ADDITIONAL_HOSTS}.
      </p>
      {hosts.map((host, i) => {
        const problem = hostProblem(host, base, hosts.slice(0, i));
        const errorID = `${id}-error-${i}`;
        return (
          <div key={i} className="space-y-1">
            <div className="flex gap-2">
              <Input
                value={host}
                aria-label={`Additional host ${i + 1}`}
                placeholder="payouts.vendor.example.com"
                onChange={(e) => set(hosts.map((h, j) => (j === i ? e.target.value : h)))}
                aria-invalid={problem ? true : undefined}
                aria-describedby={problem ? errorID : undefined}
                className={cn("font-mono", problem && "border-destructive")}
              />
              <Button
                type="button"
                variant="ghost"
                size="icon"
                aria-label={`Remove ${host || `host ${i + 1}`}`}
                onClick={() => set(hosts.filter((_, j) => j !== i))}
                className="text-muted-foreground hover:text-destructive"
              >
                <Trash2 />
              </Button>
            </div>
            {problem && (
              <p id={errorID} className="text-xs text-destructive">
                {problem}
              </p>
            )}
          </div>
        );
      })}
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={hosts.length >= MAX_ADDITIONAL_HOSTS}
        onClick={() => set([...hosts, ""])}
      >
        <Plus /> Add host
      </Button>
      {hosts.length > 0 && (
        <p className="text-xs text-muted-foreground">
          One sign-in and one stored secret serve the base URL and every host
          listed.
        </p>
      )}
    </div>
  );
}

// asHosts reads the stored list, which an older connection lacks.
function asHosts(v: unknown): string[] {
  return Array.isArray(v) ? v.map((h) => String(h ?? "")) : [];
}

// baseHost is the lower-case hostname of the base URL, empty while it does not
// parse.
export function baseHost(baseURL: unknown): string {
  try {
    return new URL(String(baseURL ?? "")).hostname.toLowerCase().replace(/^\[|\]$/g, "");
  } catch {
    return "";
  }
}

const HOSTNAME = /^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.?$/;
const IPV4 = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/;

// INTERNAL_IPV4 are the private, loopback, link-local, carrier-grade NAT and
// "this network" ranges, as [first octet, lowest second, highest second].
const INTERNAL_IPV4: [number, number, number][] = [
  [10, 0, 255],
  [127, 0, 255],
  [172, 16, 31],
  [192, 168, 168],
  [169, 254, 254],
  [100, 64, 127],
  [0, 0, 255],
];

// internalName is a name internal by its spelling.
function internalName(h: string): boolean {
  return h === "localhost" || /\.(localhost|internal|cluster\.local)$/.test(h) || h === "metadata.google.internal";
}

// internalIPv6 is loopback, unique-local or link-local.
function internalIPv6(h: string): boolean {
  return h === "::1" || /^f[cd]/.test(h) || /^fe[89ab]/.test(h);
}

// internalIPv4 is an address in one of INTERNAL_IPV4.
function internalIPv4(h: string): boolean {
  const m = IPV4.exec(h);
  if (!m) return false;
  const [a, b] = [Number(m[1]), Number(m[2])];
  return INTERNAL_IPV4.some(([first, lo, hi]) => a === first && b >= lo && b <= hi);
}

// internal reports a name or literal the platform treats as internal by its
// spelling: localhost, *.internal and the cluster suffixes, and the private,
// loopback, link-local and carrier-grade NAT ranges.
export function internal(host: string): boolean {
  const h = host.toLowerCase();
  if (internalName(h)) return true;
  if (h.includes(":")) return internalIPv6(h);
  return internalIPv4(h);
}

type HostCheck = (host: string, base: string, before: string[]) => string | null;

// shapeProblem is a wildcard, a scheme, path or user name in the entry.
const shapeProblem: HostCheck = (host) => {
  if (host.includes("*")) return "Wildcards are not allowed. List each host.";
  if (host.includes("://") || /[/?#]/.test(host)) return "Enter a hostname only, without https://, a port or a path.";
  if (host.includes("@")) return "Enter a hostname only, without a user name.";
  return null;
};

// repeatProblem is the base host again, or a host listed above.
const repeatProblem: HostCheck = (host, base, before) => {
  if (host === base) return "This is the base URL’s host already.";
  if (before.some((h) => h.trim().toLowerCase() === host)) return "This host is listed twice.";
  return null;
};

// nameProblem is a port, or a name that is not a hostname; an address literal
// is not read as either.
const nameProblem: HostCheck = (host) => {
  const literal = IPV4.test(host) || (host.includes(":") && !/^[^:]+:\d+$/.test(host));
  if (literal) return null;
  if (/:\d+$/.test(host)) return "Remove the port. The base URL’s port is used.";
  if (!HOSTNAME.test(host)) return "This is not a hostname.";
  return null;
};

// privateProblem is an internal host beside a base host that is not one.
const privateProblem: HostCheck = (host, base) =>
  internal(host) && !internal(base)
    ? "This host is a private address. Hosts that resolve to private addresses are refused unless the base URL is one."
    : null;

const HOST_CHECKS: HostCheck[] = [shapeProblem, repeatProblem, nameProblem, privateProblem];

// hostProblem is what is wrong with one entry, or null. before is the entries
// above it, for a host listed twice.
export function hostProblem(raw: string, base: string, before: string[]): string | null {
  const host = raw.trim().toLowerCase();
  if (host === "") return null;
  for (const check of HOST_CHECKS) {
    const problem = check(host, base, before);
    if (problem) return problem;
  }
  return null;
}
