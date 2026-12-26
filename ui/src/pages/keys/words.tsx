import type { ApiKey, KeyAccess, KeyState } from "@/api/admin/hooks/apiKeys";
import { Gap, When } from "@/components/ui/values";
import { Status } from "@/components/ui/status";
import { firstOf, listed, nameOf } from "@/lib/peopleWords";
import { sayDate, sayTimeTo, sayWhen } from "@/lib/values";

/** The states in which a key is refused, or can do nothing. */
export const BROKEN: KeyState[] = ["ended", "owner_no_access", "nothing"];
export const isBroken = (k: ApiKey) => BROKEN.includes(k.state);

export const ownerName = (k: ApiKey) => (k.owner ? nameOf(k.owner) : "A program");
const ownRoles = (k: ApiKey) => k.owner !== undefined && k.roles.length > 0;
const personas = (a: KeyAccess) => a.personas.map((p) => p.display_name);

/** Why a key can use nothing, in a few words. */
function whyNothing(k: ApiKey): string {
  if (k.state === "owner_no_access") return "Access is blocked for the owner";
  if (k.access.nothing === "external_persona") return `${listed(personas(k.access))} has no tools`;
  if (k.access.nothing === "not_confirmed") return "Needs confirmation";
  if (k.access.nothing === "owner_unknown") return "The owner is no longer a user";
  return k.owner && !ownRoles(k) ? "The owner has no persona" : "Its roles assign no persona";
}

const Small = ({ children }: { children: React.ReactNode }) => <span className="block truncate text-xs text-muted-foreground">{children}</span>;

export function BelongsTo({ k }: { k: ApiKey }) {
  if (k.owner) return <span className="wrap-anywhere">{ownerName(k)}</span>;
  return <span className="block min-w-0">A program{k.attention ? <span className="block"><ActsAsItself /></span> : k.contact && <Small>Contact: {k.contact}</Small>}</span>;
}

/** Of a program's key with a contact from before v1.200.0: somebody has to look whether that is right. */
export const ActsAsItself = () => <Status word="No longer acts as a person" tone="warn" />;

export const cannot = (k: ApiKey) => k.state === "owner_no_access" || k.access.nothing !== undefined;

export function CanActAs({ k }: { k: ApiKey }) {
  if (cannot(k)) return <span className="block min-w-0"><Status word="None" tone="bad" /><Small>{whyNothing(k)}</Small></span>;
  return <span className="block min-w-0"><span className="line-clamp-2 wrap-anywhere">{personas(k.access).join(", ")}</span>{k.owner && <Small>{ownRoles(k) ? "Custom" : "Same as owner"}</Small>}</span>;
}

/** On a phone, what is wrong with a key stands in place of what it can do. */
export function Wrong({ k }: { k: ApiKey }) {
  if (k.state === "ended") return <Status word={`Expired ${sayDate(new Date(k.expires_at!))}`} tone="bad" />;
  return <Status word="No permissions" why={whyNothing(k)} tone="bad" />;
}

export const canActAsText = (k: ApiKey) => (cannot(k) ? "None" : personas(k.access).join(", "));

/** When it was last used, and what is not known about that. */
export function LastUsed({ k }: { k: Pick<ApiKey, "last_used_at" | "created_at" | "use_known_since"> }) {
  if (k.last_used_at) return <When at={k.last_used_at} />;
  if (neverUsed(k)) return <Gap kind="never" />;
  return <Gap kind="unknown" why="Not used since the platform started recording key use." />;
}

export const neverUsed = (k: Pick<ApiKey, "created_at" | "use_known_since">) => Boolean(k.created_at && k.use_known_since && k.created_at >= k.use_known_since);

export const lastUsedText = (k: Pick<ApiKey, "last_used_at" | "created_at" | "use_known_since">) => {
  if (k.last_used_at) return `Used ${sayWhen(new Date(k.last_used_at))}`;
  return neverUsed(k) ? "Never used" : "Last use unknown";
};

export function Ends({ k }: { k: ApiKey }) {
  if (!k.expires_at) return <Gap kind="never" />;
  const at = new Date(k.expires_at);
  if (at.getTime() <= Date.now()) return <span className="block"><Status word="Expired" tone="bad" /><Small>{sayDate(at)}</Small></span>;
  if (k.state !== "ends_soon") return <>{sayDate(at)}</>;
  const left = sayTimeTo(at);
  return <span className="block"><Status word={left.charAt(0).toUpperCase() + left.slice(1)} tone="warn" /><Small>{sayDate(at)}</Small></span>;
}

/** On a phone, that it ends soon. The server says what is soon. */
export const Soon = ({ k }: { k: ApiKey }) => (k.state === "ends_soon" ? <Status word={`Expires ${sayTimeTo(new Date(k.expires_at!))}`} tone="warn" /> : null);

export const endsText = (k: ApiKey) => (k.expires_at ? sayDate(new Date(k.expires_at)) : "Never");

export const madeByText = (k: ApiKey, nameOfPerson: (email: string) => string) => {
  if (k.set_in === "file") return "Configuration file";
  if (k.made_by_owner) return "Owner";
  return k.created_by ? nameOfPerson(k.created_by) : "Unknown";
};

export function Made({ k, by }: { k: ApiKey; by: string }) {
  if (k.set_in === "file" || !k.created_at) return <Gap kind="unknown" />;
  return <span className="block min-w-0"><When at={k.created_at} /><Small>{by}</Small></span>;
}

export const rolesText = (k: ApiKey) => (k.roles.length ? firstOf(k.roles, 2) : "Same as owner");

/** What stands under a name in the list. A key of a program without a note says so. */
export const under = (k: ApiKey) => k.description || (k.owner ? "" : "No description");

/** What is wrong with a key, as a sentence, and what to do. One that has to be confirmed is told by its attention. */
export function trouble(k: ApiKey): { title: string; text: string } | null {
  if (k.state === "ended") return { title: `This key expired ${endsText(k)}.`, text: "Requests with this key are rejected." };
  if (k.state === "owner_no_access") return { title: `Access is blocked for ${ownerName(k)},`, text: "so this key does not work." };
  if (k.access.nothing === "not_confirmed") return null;
  if (k.access.nothing === "external_persona") return { title: `${listed(personas(k.access))} is for external people and has no tools,`, text: "so this key has no permissions. Assign another role." };
  if (k.access.nothing === "owner_unknown") return { title: "The owner is no longer a user,", text: "so this key has no permissions. Delete it." };
  if (k.access.nothing === "owner_no_persona") return { title: `${ownerName(k)} has no persona,`, text: "so this key has no permissions." };
  if (k.access.nothing) return { title: "None of its roles assigns a persona.", text: "The key can sign in but has no permissions. Assign another role, or add the role to a persona." };
  return null;
}
