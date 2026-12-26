import type { AccessUser, UserAccess } from "@/api/admin/hooks/users";
import { Status } from "@/components/ui/status";
import { Gap, When } from "@/components/ui/values";
import { listed, nameOf } from "@/lib/peopleWords";
import type { Tone } from "@/lib/status";
import { sayWhen } from "@/lib/values";

export const LIST = "/admin/users";

const WORDS: Record<UserAccess, { word: string; tone: Tone }> = {
  has_persona: { word: "Has a persona", tone: "ok" },
  no_persona: { word: "No persona", tone: "warn" },
  no_access: { word: "No access", tone: "bad" },
  not_signed_in: { word: "Not signed in yet", tone: "off" },
  not_confirmed: { word: "Email address not confirmed", tone: "warn" },
};

type Named = Pick<AccessUser, "email" | "address" | "first_name" | "last_name">;
export const hasName = (u: Named) => Boolean(u.first_name || u.last_name);
/** The first name in a sentence, or "They" when there is none that fits. */
export const callOf = (u: Named) => (u.first_name && u.first_name.length < 30 ? u.first_name : "");
/** "Dana has" or "They have" */
export const saying = (u: Named, one: string, many: string) => (callOf(u) ? `${callOf(u)} ${one}` : `They ${many}`);

export const isExternal = (u: Pick<AccessUser, "personas">) => Boolean(u.personas[0]?.external);
export const personasText = (u: AccessUser) => u.personas.map((p) => p.display_name).join(", ");

const roleList = (roles: string[]) => `${roles.length === 1 ? "Role" : "Roles"} ${listed(roles)}`;

/** Why somebody has no persona. */
function whyNone(u: AccessUser): string {
  if (u.access === "not_confirmed") return "Added by hand, but the email address is not confirmed";
  if (u.access === "not_signed_in") return "Added before the first sign-in";
  if (u.roles.length === 0) return "No roles were sent";
  return u.roles.length === 1 ? `The role ${u.roles[0]} gives none` : `${u.roles.length} roles give none`;
}

/** What stands under a name when something is wrong, with the reason. Nothing when they can work. */
export function statusOf(u: AccessUser) {
  if (u.access === "has_persona") return undefined;
  const said = u.access === "no_persona" ? whyNone(u) : "";
  return { ...WORDS[u.access], why: said && said.charAt(0).toLowerCase() + said.slice(1) || undefined };
}

/** What gives them their personas: "Role finance and by hand". */
export function givenBy(u: AccessUser, by: (email: string) => string): string {
  if (u.no_access) return `Set by ${by(u.no_access.by)}, ${sayWhen(new Date(u.no_access.at))}`;
  if (u.personas.length === 0) return whyNone(u);
  const roles = [...new Set(u.personas.flatMap((p) => p.roles))];
  const hand = u.personas.some((p) => p.by_hand);
  if (roles.length === 0) return "Added by hand";
  return `${roleList(roles)}${hand ? " and by hand" : ""}`;
}

export const lastText = (u: AccessUser) => (u.last_sign_in ? `Last sign-in ${sayWhen(new Date(u.last_sign_in))}` : "Never signed in");
export const Last = ({ u }: { u: AccessUser }) => (u.last_sign_in ? <When at={u.last_sign_in} /> : <Gap kind="never" />);

export function Personas({ u }: { u: AccessUser }) {
  if (u.no_access) return <Status word="No access" tone="bad" />;
  if (u.personas.length === 0) return <Gap kind="none" />;
  return <span className="block min-w-0"><span className="block truncate">{personasText(u)}</span>{isExternal(u) && <span className="block text-xs text-muted-foreground">External</span>}</span>;
}

/** "dana, ben and 4 more" as they are named. */
export const namesOf = (users: Named[]) => users.map(nameOf);

/** When a change of access counts. */
export function countsWhen(u: Pick<AccessUser, "no_access" | "access" | "last_sign_in">): string {
  if (u.no_access) return "It counts when No access is cleared.";
  if (u.access === "not_confirmed") return "It counts when the sign-in system confirms the email address.";
  if (!u.last_sign_in) return "It counts from their first sign-in, if the sign-in system confirms the email address.";
  return "It counts from their next request.";
}
