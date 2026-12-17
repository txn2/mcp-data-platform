import { useQuery } from "@tanstack/react-query";
import { apiFetch } from "../client";
import { appPath, applicationsKey, useApplicationWrite } from "./applications";

// An application's own secrets (#3116): what its scripts stored with
// platform.secret_put, who set each and when, and the connections the
// application declares they may be sent through. A value is never read.

/** One stored secret, never its value. */
export interface ApplicationSecret {
  /** What a placeholder writes: app/<application>/<name>. */
  name: string;
  secret: string;
  /** Whom it was stored for; "" for the application's own. */
  person: string;
  kind: "value" | "totp";
  set_by: string;
  set_at: string;
}

/** The Secrets panel. */
export interface ApplicationSecretsPanel {
  prefix: string;
  connections: string[];
  secrets: ApplicationSecret[];
}

const secretsKey = (app: string) => [...applicationsKey, app, "secrets"] as const;

/** The application's secrets, for its owner and administrators. */
export function useApplicationSecrets(app: string, enabled: boolean) {
  return useQuery({
    queryKey: secretsKey(app),
    queryFn: () => apiFetch<ApplicationSecretsPanel>(`${appPath(app)}/secrets`),
    enabled: enabled && app !== "",
  });
}

/** Deletes one secret: the one kept for person, or the application's own. */
export function useDeleteApplicationSecret(app: string) {
  return useApplicationWrite((input: { secret: string; person: string }) => {
    const query = input.person ? `?person=${encodeURIComponent(input.person)}` : "";
    return apiFetch<ApplicationSecretsPanel>(`${appPath(app)}/secrets/${encodeURIComponent(input.secret)}${query}`, {
      method: "DELETE",
    });
  });
}

/** Declares the connections the application's secrets may be sent through. */
export function useSetSecretConnections(app: string) {
  return useApplicationWrite((input: { connections: string[] }) =>
    apiFetch<ApplicationSecretsPanel>(`${appPath(app)}/secret-connections`, {
      method: "PUT",
      body: JSON.stringify(input),
    }),
  );
}
