import { useQueryClient } from "@tanstack/react-query";

import { basedOn, toastWithUndo, undoChange, type UndoTicket } from "@/api/changes";
import { apiFetch } from "@/api/portal/client";

// What every question about a site shares: its address, and what is read again
// after a change.

export const SITES = ["sites"] as const;
export const siteKey = (site: string) => [...SITES, site] as const;

/** "/sites/store-finder/files/folder". Each part after the site stands as it is. */
export const sitePath = (site: string, rest = "") => `/sites/${encodeURIComponent(site)}${rest}`;
export const environmentPath = (site: string, environment: string, rest = "") => sitePath(site, `/environments/${encodeURIComponent(environment)}${rest}`);

type Value = string | number | boolean | undefined;

/** "?path=img%2F&release=2", without what is not set. */
export function query(values: Record<string, Value>): string {
  const q = new URLSearchParams(Object.entries(values).flatMap(([k, v]) => (v === undefined || v === "" ? [] : [[k, String(v)]])));
  const text = q.toString();
  return text ? `?${text}` : "";
}

/** Sends a change. `version` refuses it when somebody else saved first. */
export const send = <T = void>(method: "POST" | "PUT" | "PATCH" | "DELETE", path: string, body?: unknown, version?: string) =>
  apiFetch<T>(path, { method, headers: basedOn(version), body: body === undefined ? undefined : JSON.stringify(body) });

export const post = <T = void>(path: string, body?: unknown, version?: string) => send<T>("POST", path, body, version);
export const put = <T = void>(path: string, body?: unknown, version?: string) => send<T>("PUT", path, body, version);

/** Reads the site again, all its parts, and the list of sites. */
export function useSiteRefresh(site: string) {
  const qc = useQueryClient();
  return () => {
    void qc.invalidateQueries({ queryKey: siteKey(site) });
    void qc.invalidateQueries({ queryKey: [...SITES, "list"] });
  };
}

/** Says what a change did, offers to take it back where the server can, and reads the site again. */
export function useSiteDone(site: string) {
  const refresh = useSiteRefresh(site);
  return (text: string, undo?: UndoTicket | (() => Promise<unknown>), done?: string) => {
    toastWithUndo(text, typeof undo === "function" ? undo : undo && (() => undoChange(undo)), refresh, done);
    refresh();
  };
}
