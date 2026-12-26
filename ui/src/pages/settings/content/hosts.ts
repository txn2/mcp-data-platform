// The addresses of websites, as the sections of Settings take them (#3516,
// #3517, #3518). The server checks them again.

const HOST = /^(\*\.)?([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(:\d{1,5})?$/;
const LOCAL = /^http:\/\/(localhost|127\.0\.0\.1)(:\d{1,5})?$/i;
const MOST_HOST = 253;
const MOST_PORT = 65_535;

/** What is left of a pasted address: no https://, no slash at its end. */
export const bareHost = (text: string): string => (LOCAL.test(text.trim()) ? text.trim().toLowerCase() : text.trim().toLowerCase().replace(/^https:\/\//, "").replace(/\/$/, ""));

/** Whether it is one address or, with *., every subdomain. */
export const isHost = (text: string): boolean => HOST.test(text) && text.length <= MOST_HOST && Number(text.split(":")[1] ?? 1) <= MOST_PORT;

export function hostProblem(text: string): string {
  const host = bareHost(text);
  if (/^http:/.test(host)) return "It has to start with https://.";
  if (/[\s,;]/.test(host)) return "This is more than one address. Put each one in a row of its own.";
  if (host.includes("/")) return `It can have no path. Use ${host.split("/")[0]}.`;
  if (Number(host.split(":")[1] ?? 1) > MOST_PORT) return "It has a port that does not exist.";
  return isHost(host) ? "" : "This is not a website address. It should look like player.example.com.";
}

/** The same, where a page on somebody's own computer is allowed too. */
export const siteProblem = (text: string): string => (LOCAL.test(text.trim()) ? "" : hostProblem(text));

/** Whether an entry of a list allows a website: "*.example.com" allows shop.example.com. */
export const covers = (entry: string, host: string): boolean => entry === host || (entry.startsWith("*.") && host.endsWith(entry.slice(1)));

const IPV4 = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/;

function isIPv6(text: string): boolean {
  if (!text.includes(":") || /[[\]%/]/.test(text)) return false;
  try {
    return new URL(`http://[${text}]/`).hostname.length > 0;
  } catch {
    return false;
  }
}

export function ipProblem(text: string): string {
  if (IPV4.test(text) || isIPv6(text)) return "";
  if (/[a-z]{2}/i.test(text) && !text.includes(":")) return "This is a name. Type an IP address, such as 203.0.113.10.";
  return "This is not an IP address. It should look like 203.0.113.10 or 2001:db8::10.";
}

const bitsOf = (range: string) => {
  const [, address = "", length = ""] = /^(.+)\/(\d{1,3})$/.exec(range) ?? [];
  const all = IPV4.test(address) ? 32 : 128;
  return { address, all, length: Number(length) };
};

export function rangeProblem(text: string): string {
  if (!text.includes("/")) return "This needs a range such as 10.20.0.0/16.";
  const { address, all, length } = bitsOf(text);
  const fits = (IPV4.test(address) || isIPv6(address)) && length <= all;
  return fits ? "" : "This is not a range. It should look like 10.20.0.0/16.";
}

/** How many addresses a range has, or null when nobody can imagine the number. */
export function addressesIn(range: string): number | null {
  const { all, length } = bitsOf(range);
  return all - length > 40 ? null : 2 ** (all - length);
}
