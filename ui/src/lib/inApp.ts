const PREFIX = "/portal/";

/**
 * inApp is an item's portal address as the shell navigates to it: the server
 * gives a path, or a full address where it knows the public one (#3715). It is
 * "" for what is no page of this portal: an address of another host or of
 * another kind than http.
 */
export function inApp(address: string | undefined): string {
  if (!address) return "";
  if (address.startsWith(PREFIX)) return address.slice(PREFIX.length - 1);
  if (address.startsWith("/") && !address.startsWith("//")) return address;
  return ofFull(address);
}

/** ofFull is the path of a full address of this portal, or "". */
function ofFull(address: string): string {
  if (!URL.canParse(address)) return "";
  const { origin, protocol, pathname, search, hash } = new URL(address);
  if (!/^https?:$/.test(protocol) || origin !== window.location.origin || !pathname.startsWith(PREFIX)) return "";
  return pathname.slice(PREFIX.length - 1) + search + hash;
}

/** inBase is the other way: the address the browser needs for a path of the shell. */
export const inBase = (path: string): string => import.meta.env.BASE_URL.replace(/\/+$/, "") + path;
