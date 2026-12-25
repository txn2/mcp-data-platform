import type { Access, Endpoint, Traffic } from "@/api/automations/endpoints";
import { formatShare } from "@/lib/chart";
import { plural, sayDuration } from "@/lib/values";

// What the pages say about an endpoint: who can call it, and how it does.

export const ACCESS: Record<Access, { name: string; help: string }> = {
  authenticated: { name: "Signed in or with an API key", help: "Only the personas and API keys that are chosen, and administrators" },
  public: { name: "Anyone, without a check", help: "Everyone who knows the address" },
  bot_check: { name: "Anyone, after a bot check", help: "Everyone who passes the check" },
  application: { name: "Signed in to the application", help: "People that the sign-in of the application accepts" },
};

export const METHODS: { value: string; label: string; help: string }[] = [
  { value: "GET", label: "GET", help: "To read something" },
  { value: "POST", label: "POST", help: "To send something, such as an order" },
  { value: "PUT", label: "PUT", help: "To replace something" },
  { value: "PATCH", label: "PATCH", help: "To change a part of something" },
  { value: "DELETE", label: "DELETE", help: "To delete something" },
];

export const EVERYONE = "*";
const KIND: Record<string, string> = { persona: "Persona", api_key: "API key", deleted_key: "Deleted API key" };

/** "persona:analyst" as "Persona analyst". */
export function sayCaller(caller: string): string {
  if (caller === EVERYONE) return "Everyone signed in, all API keys";
  if (caller === "anonymous") return "Anyone";
  const at = caller.indexOf(":");
  const kind = KIND[caller.slice(0, at)];
  return kind ? `${kind} ${caller.slice(at + 1)}` : caller;
}

function sayCallers(callers: string[]): string {
  if (callers.length === 0) return "Only administrators";
  if (callers.includes(EVERYONE)) return sayCaller(EVERYONE);
  if (callers.length === 1) return sayCaller(callers[0]!);
  const of = (kind: string) => callers.filter((c) => c.startsWith(`${kind}:`)).length;
  return [of("persona") && plural(of("persona"), "persona"), of("api_key") && plural(of("api_key"), "API key")].filter(Boolean).join(", ") || "Only administrators";
}

/** Who that is, under the name of the way in. */
export function sayWho(e: Pick<Endpoint, "access" | "bot_check" | "callers">): string | undefined {
  if (e.access === "bot_check") return e.bot_check && `Check: ${e.bot_check}`;
  return e.access === "authenticated" ? sayCallers(e.callers) : undefined;
}

export const shareOf = ({ failed, requests }: Pick<Traffic, "failed" | "requests">): string => (failed === requests ? "all" : formatShare(failed, requests));
export const sayTime = (ms: number | undefined): string => (ms === undefined ? "None" : sayDuration(ms));
export const addressOf = (e: Pick<Endpoint, "name" | "form">): string => `/${e.form ? "forms" : "endpoints"}/${e.name}`;

/** The last part of an address, as the server keeps it. */
export const slugOf = (text: string): string =>
  text.toLowerCase().replace(/^https?:\/\/[^/]+/, "").replace(/^\/?(forms|endpoints)\//, "").normalize("NFD").replace(/\p{M}/gu, "").replace(/[^a-z0-9_-]+/g, "-").replace(/^[-_]+|-+$/g, "").slice(0, 63);
