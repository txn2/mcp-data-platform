import { ApiError } from "@/api/admin/client";
import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { sayPath } from "../settingNames";

export interface Refusal {
  title: string;
  text: string;
  /** What the platform or the other system said, word for word. */
  said?: string;
}

const BY_HAND = "Register an app there, choose “I registered it myself”, and enter its client ID and secret.";
const OF_REGISTRATION: Record<string, Refusal> = {
  "registration-not-offered": { title: "This server does not let the portal register itself.", text: BY_HAND },
  "registration-not-trusted": { title: "What this server says about its sign-in cannot be trusted.", text: `Check the address. If it is right, ask who runs the server. ${BY_HAND}` },
  "registration-failed": { title: "The portal could not register itself at this server.", text: `Try it again in a moment. If it fails again: ${BY_HAND.charAt(0).toLowerCase()}${BY_HAND.slice(1)}` },
};

/** The last part of a problem's type, which names the refusals that have their own words. */
function typeOf(body: unknown): string {
  const type = (body as { type?: unknown } | null | undefined)?.type;
  return typeof type === "string" ? (type.split(":").pop() ?? "") : "";
}

/** The secrets that the server asks for again, by their place in the settings. */
export function askedAgain(error: unknown): string[] {
  if (!(error instanceof ApiError) || typeOf(error.body) !== "enter-secret-again") return [];
  const { fields } = error.body as { fields?: unknown };
  return Array.isArray(fields) ? fields.map(String) : [];
}

/** Why a connection was not saved, and what is still true. */
export function sayRefusal(kind: ConnectionKind, error: unknown): Refusal {
  if (!(error instanceof ApiError)) return { title: "It was not saved.", text: "Your network connection dropped. Everything you typed is still here." };
  const again = askedAgain(error);
  if (again.length) return { title: "It was not saved.", text: `Still to enter: ${again.map((path) => sayPath(kind, path)).join(", ")}. The reason is beside each field.` };
  const registering = OF_REGISTRATION[typeOf(error.body)];
  if (registering) return { ...registering, title: `It was not saved. ${registering.title}`, said: error.detail };
  if (error.status === 409) return { title: "It was not saved.", text: "There is already a connection with this name. Choose another name.", said: error.detail };
  if (error.status === 400) return { title: "It was not saved.", text: "The platform cannot open a connection with these settings. It said:", said: error.detail };
  return { title: "It was not saved.", text: "Everything you typed is still here. The platform said:", said: error.detail };
}
