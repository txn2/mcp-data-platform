import type { OAuthClient } from "@/api/admin/hooks/oauthClients";

export const SOURCE: Record<OAuthClient["source"], string> = {
  portal: "Portal",
  configuration: "Configuration file",
  removed_configuration: "Removed from the configuration file",
  registered_itself: "Automatic registration",
};

const WHY_NOT: Partial<Record<OAuthClient["source"], string>> = {
  configuration: "Set in the configuration file",
  registered_itself: "Registered automatically",
  removed_configuration: "Not registered in the portal",
};

/** Why a client's name, addresses and secret cannot be changed. */
export const whyNotChange = (c: OAuthClient) => WHY_NOT[c.source];
export const whyNotRevoke = (c: OAuthClient) => (c.source === "configuration" ? "Remove it from the configuration file first" : undefined);

const LOCAL = /^http:\/\/(localhost|127\.0\.0\.1|\[::1\])(:\d+)?([/?]|$)/i;
const WHOLE = "must be a full address, such as https://app.example.com/callback.";

/** The first rule that an address breaks says why: the rules of the server, before it is asked. */
const RULES: [(uri: string) => boolean, string | ((uri: string) => string)][] = [
  [(u) => u.includes("*"), "cannot contain *. Enter one exact address."],
  [(u) => /[\s\\#]/.test(u), "cannot contain spaces, backslashes or #."],
  [(u) => /^[a-z][a-z0-9+.-]*:\/\/[^/]*@/i.test(u), "cannot contain a username."],
  [(u) => /^http:/i.test(u) && !LOCAL.test(u), "must start with https://. Only localhost can use http://."],
  [(u) => /^(javascript|data|vbscript|file|blob|about|view-source):/i.test(u), (u) => `cannot start with ${u.split(":")[0]!.toLowerCase()}:.`],
  [(u) => /^https?:/i.test(u) && !/^https?:\/\/[^/?]+/i.test(u), WHOLE],
  [(u) => /^https?:\/\/[^/]*%/i.test(u), "has an invalid host name."],
  [(u) => !/^[a-z][a-z0-9+.-]*:.+/i.test(u), WHOLE],
];

/** What is wrong with an address that people return to, or "". It goes on after "Redirect URI 2". */
export function wrongUri(uri: string): string {
  const [, why] = RULES.find(([broken]) => broken(uri.trim())) ?? [];
  return typeof why === "function" ? why(uri.trim()) : (why ?? "");
}
