import * as React from "react";

import { startSignIn, type OAuthRegistration } from "@/api/admin/hooks/connectionPage";
import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { inBase } from "@/lib/inApp";
import { pageOf } from "./words";

/** Why the service does not know the portal: it forgot it, the secret it gave has ended, or it was never told. */
export type Lost = "" | "gone" | "secret" | "none";

export const LOST: Record<Exclude<Lost, "">, { title: string; text: string }> = {
  gone: { title: "The sign-in service does not know the portal any more", text: "Signing in fails until the portal registers again." },
  secret: { title: "The client secret has expired", text: "The sign-in service gave the portal a secret for a certain time. Signing in fails until the portal registers again." },
  none: { title: "The portal is not registered yet", text: "The portal registers itself at the sign-in service. Then someone signs in." },
};

export function lostOf(client: OAuthRegistration | null | undefined, never: boolean): Lost {
  if (!client) return "";
  if (client.secret_expires_at && new Date(client.secret_expires_at) < new Date()) return "secret";
  if (!client.needs_registration) return "";
  return never && !client.client_id ? "none" : "gone";
}

/** An address of the web, and nothing a script could hide in. */
const isWebAddress = (address: string) => /^https?:\/\//i.test(address);

/** Goes to the page of the service in this tab. The service sends the person back to the sign-in of the connection. */
export function useSignIn(connection: Pick<ListedConnection, "kind" | "name">) {
  const [going, setGoing] = React.useState(false);
  const [error, setError] = React.useState("");
  const start = React.useCallback(async (again?: string) => {
    setGoing(true);
    setError("");
    try {
      const { authorization_url: address } = await startSignIn(connection, again ? { again } : { return_url: inBase(pageOf(connection, "sign-in")) });
      if (!isWebAddress(address)) throw new Error("The sign-in address in the settings is not a web address.");
      window.location.assign(address);
    } catch (e) {
      setError((e as Error).message);
      setGoing(false);
    }
  }, [connection]);
  return { start: () => void start(), again: start, going, error };
}
