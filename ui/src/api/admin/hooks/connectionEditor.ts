import { useMutation, useQuery } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { apiFetch } from "../client";
import { connectionPath, useConnectionsChanged, type ConnectionKind } from "./connectionList";

// Adding a connection and changing one (#3470 to #3477): its settings are
// tried before they are saved, files are read by the server, and names are
// checked while they are typed.

export type Config = Record<string, unknown>;

export interface Settings {
  kind: ConnectionKind;
  name: string;
  config: Config;
}

export interface EditorFacts {
  /** How many servers run the portal, 0 when it is not known. */
  servers: number;
  /** What an app at another service is registered with. */
  redirect_url: string;
}

export interface CheckedTool {
  name: string;
  /** Its name in the portal. */
  local_name: string;
  description?: string;
}

export interface CheckAnswer {
  state: "works" | "refused" | "down" | "enter_again" | "waiting" | "sign_in";
  detail?: string;
  /** What the other system said. */
  error?: string;
  /** The secrets to enter again, because the address changed. */
  fields?: string[];
  waiting_for?: string[];
  names?: { catalogs?: string[]; schemas?: string[]; buckets?: string[]; error?: string };
  tools?: CheckedTool[] | null;
  /** For programs, with routes to call. A page says the same in its own words. */
  warnings?: string[];
  at: string;
}

/** One value in the answer of a sign-in. Its text is never sent, only how long it is. */
export interface AnswerPlace {
  source: string;
  kind: string;
  length?: number;
}

export interface SavedConnection {
  name: string;
  version?: string;
  warnings?: string[];
  waiting_for?: string[];
}

export interface CatalogChoice {
  id: string;
  name: string;
  version?: string;
  operations: number;
  /** Its description names the host of the address. */
  fits: boolean;
}

export type FileKind = "certificate" | "key" | "google_key";

export interface FileFacts {
  ok: boolean;
  reason?: string;
  subject?: string;
  issuer?: string;
  not_after?: string;
  certificates?: number;
  google?: { client_email: string; project_id?: string; private_key_id?: string };
}

const PATH = "/connection-instances";
const KEY = ["connection-editor"] as const;

const post = <T>(path: string, body?: unknown) => apiFetch<T>(`${PATH}${path}`, { method: "POST", body: body === undefined ? undefined : JSON.stringify(body) });

export const useEditorFacts = () => useQuery({ queryKey: [...KEY, "facts"], queryFn: () => apiFetch<EditorFacts>(`${PATH}/editor`), staleTime: 300_000 });

/** Whether a new connection can have this name. */
export const nameAvailable = (kind: ConnectionKind, name: string) => apiFetch<{ available: boolean; reason?: string }>(`${PATH}/name-available?${new URLSearchParams({ kind, name })}`);

export const useNameAvailable = (kind: ConnectionKind, name: string) =>
  useQuery({
    queryKey: [...KEY, "name", kind, name],
    queryFn: () => nameAvailable(kind, name),
    enabled: name !== "",
    gcTime: 0,
  });

/** Nothing typed into the form stays in memory after the page is left. */
export const useCheckSettings = () => useMutation({ gcTime: 0, mutationFn: (settings: Settings) => post<CheckAnswer>("/check", settings) });

export const useTrySignIn = () => useMutation({ gcTime: 0, mutationFn: (settings: Settings) => post<CheckAnswer & { places?: AnswerPlace[] | null }>("/try-sign-in", settings) });

export const readFile = (kind: FileKind, text: string) => post<FileFacts>("/read-file", { kind, text });

export const useCatalogChoices = (kind: ConnectionKind, address: string) =>
  useQuery({
    queryKey: [...KEY, "catalogs", kind, address],
    queryFn: () => apiFetch<{ items: CatalogChoice[] | null }>(`${PATH}/catalog-choices?${new URLSearchParams({ kind, address })}`).then((a) => a.items ?? []),
  });

/** Makes a catalog of the API description that an old connection still has in its settings. */
export const useDescriptionToCatalog = (name: string) =>
  useMutation({ mutationFn: () => post<{ id: string; name: string }>(`/api/${encodeURIComponent(name)}/description-to-catalog`) });

export interface SaveInput extends Settings {
  description: string;
  /** The stored secrets that the settings name. Saving lets the connection send them. */
  secrets: string[];
  /** The version that was changed. Left out for a new connection. */
  version?: string;
}

/** The settings as they are saved now, with the version a change is based on. */
export async function readSaved({ kind, name }: Pick<Settings, "kind" | "name">): Promise<{ version: string; description: string; config: Config }> {
  const [one, all] = await Promise.all([
    apiFetch<{ version?: string }>(`${connectionPath(kind, name)}/state`),
    apiFetch<(Omit<Settings, "config"> & { description?: string; config?: Config })[]>(`${PATH}/effective`),
  ]);
  const saved = all.find((c) => c.kind === kind && c.name === name);
  return { version: one.version ?? "", description: saved?.description ?? "", config: saved?.config ?? {} };
}

const saveConnection = ({ kind, name, config, description, secrets, version }: SaveInput) =>
  apiFetch<SavedConnection>(connectionPath(kind, name), {
    method: "PUT",
    headers: version === undefined ? { "If-None-Match": "*" } : basedOn(version),
    body: JSON.stringify({ config, description, ...(secrets.length ? { allow_secrets: secrets } : {}) }),
  });

export function useSaveConnection() {
  const changed = useConnectionsChanged();
  return useMutation({ gcTime: 0, mutationFn: saveConnection, onSuccess: () => changed() });
}
