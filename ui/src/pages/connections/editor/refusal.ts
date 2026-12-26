import { ApiError } from "@/api/admin/client";
import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { sayPath } from "../settingNames";

export interface Refusal {
  title: string;
  text: string;
  /** What the platform or the other system said, word for word. */
  said?: string;
}

const BY_HAND = "Register an app there, choose “Manual”, and enter its client ID and secret.";
const OF_REGISTRATION: Record<string, Refusal> = {
  "registration-not-offered": { title: "This server does not support automatic registration.", text: BY_HAND },
  "registration-not-trusted": { title: "The sign-in information of this server is not valid.", text: `Check the address. If it is correct, contact the administrator of the server. ${BY_HAND}` },
  "registration-failed": { title: "Automatic registration at this server failed.", text: `Try again in a moment. If it fails again: ${BY_HAND.charAt(0).toLowerCase()}${BY_HAND.slice(1)}` },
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
  if (!(error instanceof ApiError)) return { title: "The connection could not be saved.", text: "Check your network connection. Your changes are still on this page." };
  const again = askedAgain(error);
  if (again.length) return { title: "The connection could not be saved.", text: `Missing: ${again.map((path) => sayPath(kind, path)).join(", ")}. See the message at each field.` };
  const registering = OF_REGISTRATION[typeOf(error.body)];
  if (registering) return { ...registering, title: `The connection could not be saved. ${registering.title}`, said: error.detail };
  if (error.status === 409) return { title: "The connection could not be saved.", text: "A connection with this name already exists. Choose another name.", said: error.detail };
  if (error.status === 400) return { title: "The connection could not be saved.", text: "The connection cannot be opened with these settings. Details:", said: error.detail };
  return { title: "The connection could not be saved.", text: "Your changes are still on this page. Details:", said: error.detail };
}
