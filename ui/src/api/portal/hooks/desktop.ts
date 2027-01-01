import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch as adminFetch } from "@/api/admin/client";
import { homeZone } from "@/lib/fieldTime";
import { apiFetch } from "../client";
import type { EmailCategory } from "./notifications";

// The desktop app (#3720): the computers it is signed in on, what it alerts to
// (#3606), and the page that confirms a sign-in.

/** One computer on which a person is signed in to the app. */
export interface DesktopDevice {
  id: string;
  /** The computer's own name for itself, which comes from outside. */
  name: string;
  /** "macOS", "Windows" or "Linux". Empty when the app did not say. */
  system: string;
  signed_in_at: string;
  last_used_at: string;
}

interface DeviceList {
  devices: DesktopDevice[];
}

const MINE = ["portal", "desktop", "devices"] as const;
const DEVICES = "/desktop/devices";

export const useMyDevices = () => useQuery({ queryKey: MINE, queryFn: () => apiFetch<DeviceList>(DEVICES) });

export function useRemoveMyDevice() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => apiFetch<void>(`${DEVICES}/${encodeURIComponent(id)}`, { method: "DELETE" }),
    // One that somebody else took away meanwhile is gone from the list too.
    onSettled: () => qc.invalidateQueries({ queryKey: MINE }),
  });
}

const theirs = (email: string) => ["people", "devices", email] as const;
const theirPath = (email: string) => `/people/${encodeURIComponent(email)}/devices`;

/** Another person's computers, for an administrator. */
export const usePersonDevices = (email: string) => useQuery({ queryKey: theirs(email), queryFn: () => adminFetch<DeviceList>(theirPath(email)) });

export function useRemovePersonDevice(email: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => adminFetch<void>(`${theirPath(email)}/${encodeURIComponent(id)}`, { method: "DELETE" }),
    onSettled: () => qc.invalidateQueries({ queryKey: theirs(email) }),
  });
}

// ---- alerts ----

export interface QuietHours {
  on: boolean;
  /** "20:00", on the clock of `zone`. */
  from: string;
  to: string;
  zone: string;
}

export interface AlertSettings {
  /** What the app alerts to. */
  kinds: EmailCategory[];
  quiet: QuietHours;
  /** Off: an alert says who wrote and not what. */
  show_message: boolean;
}

const ALERTS = ["portal", "desktop", "alerts"] as const;
/** With where the reader is: quiet hours that nobody set yet are given on that clock. */
const alertsPath = () => `/desktop/alerts?tz=${encodeURIComponent(homeZone())}`;

export const useAlertSettings = () => useQuery({ queryKey: ALERTS, queryFn: () => apiFetch<AlertSettings>(alertsPath()) });

export function useSaveAlertSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (change: Partial<AlertSettings>) => apiFetch<AlertSettings>(alertsPath(), { method: "PUT", body: JSON.stringify(change) }),
    // Two choices made in a row are saved one after the other, as they were made.
    scope: { id: "desktop-alerts" },
    onSuccess: (saved) => qc.setQueryData(ALERTS, saved),
  });
}

/** Sends an alert to every open app of the person, and names the computers it went to. */
export const useTestAlert = () => useMutation({ mutationFn: () => apiFetch<{ sent_to: string[] }>("/desktop/alerts/test", { method: "POST" }) });

// ---- the sign-in of the app, in the browser ----

export type DesktopSignIn =
  | {
      state: "ask";
      /** Belongs to this one sign-in, and is sent back with the answer. */
      token: string;
      name: string;
      email: string;
      device: string;
      /** Where to sign in with another account instead. */
      other: string;
    }
  | {
      state: "failed";
      /** The code of `faultOf`. */
      error: string;
      /** Where to try again, while the app still waits for it. */
      again?: string;
    }
  | { state: "over" };

/** What leads back to the app. */
export interface BackToApp {
  /** The `plexara://` address the app is waiting for. */
  open: string;
  /** How many seconds it works. */
  seconds: number;
}

const SIGN_IN = "/portal/auth/desktop";

// Nobody is signed in to the portal here, so none of its own requests are used:
// a 401 would lead to the portal's sign-in. The token in the body is what the
// server checks an answer by.
async function answerOf<T>(path: string, body?: unknown): Promise<T | null> {
  const post = { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
  const res = await fetch(`${SIGN_IN}/${path}`, { credentials: "include", ...(body !== undefined && post) });
  // The sign-in it was about has ended.
  if (res.status === 404 || res.status === 410) return null;
  if (!res.ok) throw new Error(`status ${res.status}`);
  return (res.status === 204 ? {} : await res.json()) as T;
}

/** The sign-in that this browser is in the middle of. It is read once: another answer would only take the question away. */
export const useDesktopSignIn = () =>
  useQuery({
    queryKey: ["desktop-sign-in"],
    queryFn: async () => (await answerOf<DesktopSignIn>("request")) ?? ({ state: "over" } as const),
    staleTime: Infinity,
    retry: false,
  });

/** Says yes. Null when the sign-in has ended meanwhile. */
export const useConfirmDesktopSignIn = () => useMutation({ gcTime: 0, mutationFn: (token: string) => answerOf<BackToApp>("confirm", { token }) });

export const useCancelDesktopSignIn = () => useMutation({ mutationFn: (token: string) => answerOf<object>("cancel", { token }) });
