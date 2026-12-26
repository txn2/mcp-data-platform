import type { OAuthClient } from "@/api/admin/hooks/oauthClients";

export const SOURCE: Record<OAuthClient["source"], string> = {
  portal: "Registered here",
  configuration: "The configuration file",
  removed_configuration: "Removed from the configuration file",
  registered_itself: "Registered itself",
};

const WHY_NOT: Partial<Record<OAuthClient["source"], string>> = {
  configuration: "It is set in the configuration file",
  registered_itself: "It registered itself",
  removed_configuration: "It was not registered here",
};

/** Why a client's name, addresses and secret cannot be changed. */
export const whyNotChange = (c: OAuthClient) => WHY_NOT[c.source];
export const whyNotRevoke = (c: OAuthClient) => (c.source === "configuration" ? "First remove it from the configuration file" : undefined);

const LOCAL = /^http:\/\/(localhost|127\.0\.0\.1|\[::1\])(:\d+)?([/?]|$)/i;
const WHOLE = "has to be a whole address, such as https://app.example.com/callback.";

/** The first rule that an address breaks says why: the rules of the server, before it is asked. */
const RULES: [(uri: string) => boolean, string | ((uri: string) => string)][] = [
  [(u) => u.includes("*"), "can have no *. It has to be one address."],
  [(u) => /[\s\\#]/.test(u), "can have no spaces, backslashes or #."],
  [(u) => /^[a-z][a-z0-9+.-]*:\/\/[^/]*@/i.test(u), "can have no user name."],
  [(u) => /^http:/i.test(u) && !LOCAL.test(u), "has to start with https://. Only localhost can have http://."],
  [(u) => /^(javascript|data|vbscript|file|blob|about|view-source):/i.test(u), (u) => `cannot start with ${u.split(":")[0]!.toLowerCase()}:.`],
  [(u) => /^https?:/i.test(u) && !/^https?:\/\/[^/?]+/i.test(u), WHOLE],
  [(u) => /^https?:\/\/[^/]*%/i.test(u), "has a server name that is not valid."],
  [(u) => !/^[a-z][a-z0-9+.-]*:.+/i.test(u), WHOLE],
];

/** What is wrong with an address that people return to, or "". It goes on after "Redirect URI 2". */
export function wrongUri(uri: string): string {
  const [, why] = RULES.find(([broken]) => broken(uri.trim())) ?? [];
  return typeof why === "function" ? why(uri.trim()) : (why ?? "");
}
