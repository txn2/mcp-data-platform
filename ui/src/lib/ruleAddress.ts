// Whether the portal refuses to connect to an address, read as the server reads
// it (internal/egressguard): the ranges added for this portal come first, then
// the ones that are always refused.

type Bytes = number[];

const OLD = 4;
const NEW = 16;

function readOld(text: string): Bytes | null {
  const parts = text.split(".");
  // Written with a leading zero, a number means something else to some programs. The server refuses it too.
  if (parts.length !== OLD || !parts.every((p) => /^(0|[1-9]\d{0,2})$/.test(p))) return null;
  const bytes = parts.map(Number);
  return bytes.every((b) => b < 256) ? bytes : null;
}

const groupsOf = (text: string) => (text ? text.split(":") : []);

/** The last part may be written as an old address: ::ffff:10.0.0.1. */
function withoutDots(text: string): string {
  const at = text.lastIndexOf(":") + 1;
  if (!text.includes(".")) return text;
  const old = readOld(text.slice(at));
  if (!old) return "";
  const pair = (i: number) => ((old[i] ?? 0) * 256 + (old[i + 1] ?? 0)).toString(16);
  return `${text.slice(0, at)}${pair(0)}:${pair(2)}`;
}

function readNew(text: string): Bytes | null {
  const halves = withoutDots(text).split("::");
  if (halves.length > 2) return null;
  const start = groupsOf(halves[0] ?? "");
  const end = groupsOf(halves[1] ?? "");
  const left = NEW / 2 - start.length - end.length;
  // "::" stands for one group of zeros or more.
  if (halves.length === 2 ? left < 1 : left !== 0) return null;
  const groups = [...start, ...Array<string>(left).fill("0"), ...end];
  if (!groups.every((g) => /^[0-9a-f]{1,4}$/i.test(g))) return null;
  return groups.flatMap((g) => [parseInt(g, 16) >> 8, parseInt(g, 16) & 255]);
}

const MAPPED = [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 255, 255];

/** ::ffff:10.0.0.1 is the old address it holds. */
const unmapped = (bytes: Bytes): Bytes => (bytes.length === NEW && MAPPED.every((b, i) => bytes[i] === b) ? bytes.slice(MAPPED.length) : bytes);

/** An address, or null when this is not a whole one. */
export function readAddress(text: string): Bytes | null {
  const bare = text.trim().replace(/^\[(.*)\]$/, "$1").replace(/%.*$/, "");
  const bytes = bare.includes(":") ? readNew(bare) : readOld(bare);
  return bytes && unmapped(bytes);
}

function readRange(range: string): { bytes: Bytes; bits: number } | null {
  const [address = "", size] = range.split("/");
  const bytes = readAddress(address);
  if (!bytes) return null;
  // The size of a mapped range counts the part in front of the old address too.
  const front = address.includes(":") && bytes.length === OLD ? MAPPED.length * 8 : 0;
  return { bytes, bits: size === undefined ? bytes.length * 8 : Number(size) - front };
}

function inside(address: Bytes, range: string): boolean {
  const of = readRange(range);
  if (!of || of.bytes.length !== address.length) return false;
  return address.every((b, i) => {
    const free = 8 - Math.min(Math.max(of.bits - i * 8, 0), 8);
    return b >> free === (of.bytes[i] ?? 0) >> free;
  });
}

/** What is always refused, the closest description first. */
export const ALWAYS_REFUSED: { name: string; ranges: string[] }[] = [
  { name: "This computer", ranges: ["127.0.0.0/8", "::1/128"] },
  { name: "Private networks", ranges: ["10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"] },
  { name: "Networks shared by an internet provider", ranges: ["100.64.0.0/10"] },
  { name: "The local network link, and the address where a cloud keeps its keys", ranges: ["169.254.0.0/16", "fe80::/10"] },
  { name: "Many receivers at once", ranges: ["224.0.0.0/4", "ff00::/8"] },
  { name: "No address at all", ranges: ["0.0.0.0/32", "::/128"] },
  { name: "An old address hidden inside a new one", ranges: ["64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "::/96"] },
];
const LOCAL_TRANSLATION = "64:ff9b:1::/48";
const TUNNEL = "2002::/16";
const HOLDS_AT_THE_END = ["64:ff9b::/96", LOCAL_TRANSLATION, "::/96"];

/** Every old address this one may reach. */
function heldIn(address: Bytes): Bytes[] {
  if (inside(address, TUNNEL)) return [address.slice(2, 6)];
  if (!HOLDS_AT_THE_END.some((r) => inside(address, r))) return [];
  const last = address.slice(12);
  // The server looks in both places of every one of these.
  return [last, [6, 7, 9, 10].map((i) => address[i] ?? 0)];
}

export type AddressAnswer =
  | { refused: true; range: string }
  | { refused: true; always: string }
  | { refused: true; name: true }
  | { refused: false }
  | { unknown: "name" | "incomplete" };

const INSIDE_NAME = /^(localhost|.+\.(localhost|internal|cluster\.local))\.?$/i;

function aboutName(text: string): AddressAnswer {
  if (INSIDE_NAME.test(text)) return { refused: true, name: true };
  const dotted = /[a-z]/i.test(text) && text.includes(".");
  const word = /^[a-z][\w-]*$/i.test(text) && /[g-z]/i.test(text);
  return { unknown: !text.includes(":") && (dotted || word) ? "name" : "incomplete" };
}

export function tryAddress(text: string, added: string[]): AddressAnswer {
  const address = readAddress(text);
  if (!address) return aboutName(text.trim());
  const reached = [address, ...heldIn(address)];
  const range = added.find((r) => reached.some((a) => inside(a, r)));
  if (range) return { refused: true, range };
  const always = ALWAYS_REFUSED.find((a) => a.ranges.some((r) => inside(address, r)));
  return always ? { refused: true, always: always.name } : { refused: false };
}

const COUNT = "en-US";

/** "256 addresses, 203.0.113.0 to 203.0.113.255" */
export function sayRange(range: string): string {
  const of = readRange(range);
  if (!of) return "";
  const size = 2 ** (of.bytes.length * 8 - of.bits);
  if (size === 1) return "One address";
  if (of.bytes.length === NEW) return "A range of IPv6 addresses";
  const at = of.bytes.reduce((n, b) => n * 256 + b, 0);
  const low = Math.floor(at / size) * size;
  const dotted = (n: number) => [24, 16, 8, 0].map((k) => Math.floor(n / 2 ** k) % 256).join(".");
  return `${size.toLocaleString(COUNT)} addresses, ${dotted(low)} to ${dotted(low + size - 1)}`;
}
