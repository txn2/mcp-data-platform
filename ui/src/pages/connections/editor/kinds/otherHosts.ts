// Other hosts of the same company, by the rules the server refuses them with.

const NAME = /^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.?$/;
const NUMBERS = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/;

/** The ranges of addresses that are only for the inside of a network, by the first number and the lowest and highest second one. */
const INSIDE: [number, number, number][] = [[10, 0, 255], [127, 0, 255], [172, 16, 31], [192, 168, 168], [169, 254, 254], [100, 64, 127], [0, 0, 255]];

const insideName = (h: string) => h === "localhost" || /\.(localhost|internal|cluster\.local)$/.test(h);
const insideSix = (h: string) => h.includes(":") && (h === "::1" || /^(f[cd]|fe[89ab])/.test(h));

function insideNumbers(h: string): boolean {
  const m = NUMBERS.exec(h);
  return m !== null && INSIDE.some(([first, low, high]) => Number(m[1]) === first && Number(m[2]) >= low && Number(m[2]) <= high);
}

/** Whether a host can only be reached inside the network. */
export function isInside(host: string): boolean {
  const h = host.toLowerCase();
  return insideName(h) || insideSix(h) || insideNumbers(h);
}

export function hostOf(address: string): string {
  try {
    return new URL(address.trim()).hostname.toLowerCase().replace(/^\[|\]$/g, "");
  } catch {
    return "";
  }
}

type Check = (host: string, base: string) => string;

const notAHost: Check = (h) => {
  if (h.includes("*")) return "It has a *. Enter each host.";
  if (/[/?#]/.test(h)) return "It has more than a host name. Leave out https:// and the path.";
  return h.includes("@") ? "It has a user name in it. Leave it out." : "";
};
const notAName: Check = (h) => {
  if (NUMBERS.test(h) || insideSix(h)) return "";
  if (/^[^:]+:\d+$/.test(h)) return "It has a port. Leave it out: the port of the address above is used.";
  return NAME.test(h) ? "" : "It is not a host name.";
};
const notReachable: Check = (h, base) => {
  if (h === base) return "It is the host of the address above.";
  return isInside(h) && !isInside(base) ? "It is a private address. That is only possible when the address above is private too." : "";
};

/** What is wrong with one more host, or "". `address` is the one above. */
export function wrongOtherHost(text: string, address: string): string {
  if (/^http:/i.test(address.trim())) return "Other hosts are only possible when the address above starts with https://.";
  const host = text.trim().toLowerCase();
  return [notAHost, notAName, notReachable].map((check) => check(host, hostOf(address))).find(Boolean) ?? "";
}
