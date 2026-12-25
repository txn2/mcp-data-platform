import { useMutation, useQueryClient } from "@tanstack/react-query";

import { basedOn, toastWithUndo } from "@/api/changes";
import { useServerList } from "@/api/list";
import { apiFetch } from "@/api/portal/client";
import type { ListState } from "@/lib/list";
import { toast } from "@/lib/toast";
import { appKey, appPath } from "./one";

// What people entered in the pages of an application, such as a password, and
// where it may be sent (#3377). The server never answers a value.

export interface AppSecret {
  /** The whole name: app/<application>/<secret>. */
  name: string;
  secret: string;
  /** Who it is used for, empty for everyone. */
  person: string;
  kind: "value" | "totp";
  set_by: string;
  set_at: string;
}

export interface SecretConnections {
  prefix: string;
  /** available: false when it was deleted, or the reader may not use it. */
  connections: { name: string; available: boolean }[] | null;
  version: string;
}

/** A secret the reader may write in a variable. Its value is never answered. */
export interface UsableSecret {
  name: string;
  kind: "value" | "totp";
  /** What is written in its place. */
  placeholder: string;
  connections: string[] | null;
  /** Nobody has entered its value yet. */
  waiting: boolean;
}

export const findUsableSecrets = (app: string, q: string, signal: AbortSignal) =>
  apiFetch<{ items: UsableSecret[]; total: number }>(`${appPath(app)}/secrets/usable?${new URLSearchParams({ q, sort: "name" })}`, { signal });

const keyOf = (app: string) => [...appKey(app), "secrets"] as const;

/** `prefix`, `connections` and `version` stand in the same answer as the list. */
export const useSecretList = (app: string, state: ListState, on: boolean) =>
  useServerList<AppSecret, SecretConnections>({ queryKey: keyOf(app), path: `${appPath(app)}/secrets/list`, state, enabled: on, people: ["person"] });

/** The connections as they are saved now. */
export const readSecretConnections = (app: string) => apiFetch<SecretConnections>(`${appPath(app)}/secrets/list?limit=1`);

export function useDeleteAppSecret(app: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ secret, person }: AppSecret) => apiFetch(`${appPath(app)}/secrets/${encodeURIComponent(secret)}${person ? `?person=${encodeURIComponent(person)}` : ""}`, { method: "DELETE" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keyOf(app) });
      toast({ text: "The secret was deleted" });
    },
  });
}

export function useSecretConnections(app: string) {
  const qc = useQueryClient();
  const again = () => void qc.invalidateQueries({ queryKey: keyOf(app) });
  const put = (connections: string[], version?: string) => apiFetch<SecretConnections>(`${appPath(app)}/secret-connections`, { method: "PUT", headers: basedOn(version), body: JSON.stringify({ connections }) });
  return useMutation({
    mutationFn: ({ connections, version }: { connections: string[]; old: string[]; version?: string }) => put(connections, version),
    onSuccess: (_saved, { old }) => {
      again();
      toastWithUndo("Connections saved", () => put(old), again);
    },
  });
}
