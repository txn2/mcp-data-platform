import * as React from "react";

import { startSignIn, type OAuthRegistration } from "@/api/admin/hooks/connectionPage";
import { useConnectionsChanged, type ListedConnection } from "@/api/admin/hooks/connectionList";
import { desktopApp } from "@/lib/desktopApp";
import { inBase } from "@/lib/inApp";
import { pageOf } from "./words";

/** Why the service does not know the portal: it forgot it, the secret it gave has ended, or it was never told. */
export type Lost = "" | "gone" | "secret" | "none";

export const LOST: Record<Exclude<Lost, "">, { title: string; text: string }> = {
  gone: { title: "The portal is no longer registered at the sign-in service", text: "Register the portal again to allow sign-in." },
  secret: { title: "The client secret has expired", text: "Register the portal again to get a new client secret. You cannot sign in until then." },
  none: { title: "The portal is not registered yet", text: "Register the portal at the sign-in service first. Then sign in." },
};

export function lostOf(client: OAuthRegistration | null | undefined, never: boolean): Lost {
  if (!client) return "";
  if (client.secret_expires_at && new Date(client.secret_expires_at) < new Date()) return "secret";
  if (!client.needs_registration) return "";
  return never && !client.client_id ? "none" : "gone";
}

/** An address of the web, and nothing a script could hide in. */
const isWebAddress = (address: string) => /^https?:\/\//i.test(address);

// How long the service may take to send the person back (the server's limit for
// a sign-in), and how often the page looks meanwhile.
const TIME_TO_SIGN_IN = 10 * 60_000;
const LOOK_EVERY = 4_000;

/** While a sign-in runs in the browser, reads the connection again until it changed or the time is up. */
function useLooking(connection: Watched) {
  const [since, setSince] = React.useState<string>();
  const changed = useConnectionsChanged();
  const look = React.useRef(changed);
  look.current = changed;
  const now = JSON.stringify(connection.sign_in ?? null);
  const waiting = since !== undefined && since === now;
  React.useEffect(() => {
    if (!waiting) return;
    const timer = setInterval(() => void look.current(), LOOK_EVERY);
    const end = setTimeout(() => setSince(undefined), TIME_TO_SIGN_IN);
    return () => {
      clearInterval(timer);
      clearTimeout(end);
    };
  }, [waiting]);
  return React.useCallback(() => setSince(now), [now]);
}

type Watched = Pick<ListedConnection, "kind" | "name" | "sign_in">;

/**
 * Goes to the page of the service in this tab. The service sends the person back to the sign-in of the connection.
 * Plexara Desktop opens that page in the browser instead (#3720): how it ended is said there, and this page stays.
 */
export function useSignIn(connection: Watched) {
  const [going, setGoing] = React.useState(false);
  const [error, setError] = React.useState("");
  const startLooking = useLooking(connection);
  const start = React.useCallback(async (again?: string) => {
    setGoing(true);
    setError("");
    try {
      const { authorization_url: address } = await startSignIn(connection, again ? { again } : { return_url: inBase(pageOf(connection, "sign-in")), ...(desktopApp() && { own_window: true }) });
      if (!isWebAddress(address)) throw new Error("The sign-in URL in the settings is not valid.");
      window.location.assign(address);
      if (!desktopApp()) return;
      startLooking();
      setGoing(false);
    } catch (e) {
      setError((e as Error).message);
      setGoing(false);
    }
  }, [connection, startLooking]);
  return { start: () => void start(), again: start, going, error };
}
