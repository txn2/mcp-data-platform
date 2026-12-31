import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch, apiFetchRaw, BASE_URL } from "@/api/portal/client";
import { resourceFetchRaw } from "@/api/resources/client";
import { environmentPath, post, query, send, siteKey, sitePath } from "./base";
import type { SiteJob } from "./jobs";

// Pictures of a page as visitors see it, and what is wrong with it (#3385).
// Only the person who took one sees it, for 7 days.

export type ScreenSize = "phone" | "tablet" | "desktop";
export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

/** What to do on the page before the picture. The server never answers what was typed. */
export type CaptureStep = { click: string } | { wait_for: string } | { fill: string; value?: string };

export interface CaptureAsk {
  path: string;
  size?: ScreenSize;
  sizes?: ScreenSize[];
  width?: number;
  height?: number;
  full_page?: boolean;
  color_scheme?: "light" | "dark";
  clip_selector?: string;
  clip?: Rect;
  output_width?: number;
  format?: "png" | "jpeg";
  quality?: number;
  steps?: CaptureStep[];
  keep_scroll?: boolean;
  loaded?: boolean;
  accessibility?: boolean;
}

export type Impact = "critical" | "serious" | "moderate" | "minor";
export interface AccessibilityProblem {
  rule: string;
  impact: Impact;
  help: string;
  elements: number;
  selectors: string[];
}
export interface Accessibility {
  problems: AccessibilityProblem[];
  total: number;
  by_impact: Partial<Record<Impact, number>>;
  error?: string;
}

export interface PagePlace extends Rect {
  kind: "button" | "link" | "field" | "heading" | "picture";
  name: string;
  selector: string;
}
export interface Places {
  elements: PagePlace[];
  total: number;
  /** Where the elements with a problem are, by their selector. */
  marked?: Record<string, Rect>;
}

export interface CapturePicture {
  /** The part of the page it shows, in pixels of the page. */
  shows: Rect;
  size: string;
  y: number;
  width: number;
  height: number;
  content_type: string;
  bytes: number;
}

/** What was found on one screen. A capture of several has one in each of `pictures`. */
export interface CaptureView {
  accessibility?: Accessibility;
  loaded?: { files: { url: string; status: number }[]; total: number };
  page_width?: number;
  page_height?: number;
  places?: Places;
  size?: string;
  wider_than_screen?: boolean;
}
/** One thing the page's own Content-Security-Policy stopped. The address is "inline" for code in the page. */
export interface BlockedThing {
  directive: string;
  address: string;
  count: number;
  /** What allows an inline script or style, added to the directive. */
  hash?: string;
}
export interface CaptureFound extends CaptureView {
  status: number;
  not_found: boolean;
  failed: { url: string; status?: number; reason?: string }[];
  blocked?: BlockedThing[];
  /** How many more were blocked than are listed. */
  blocked_more?: number;
  notes: string[];
  settled: boolean;
  drawn_at: string;
  pictures?: CaptureView[];
}

export interface Capture {
  id: string;
  environment: string;
  release: number;
  path: string;
  created_at: string;
  /** When it is deleted. */
  until: string;
  asked: CaptureAsk;
  pictures: CapturePicture[];
  found?: CaptureFound;
}

type SentCapture = Omit<Capture, "pictures"> & { pictures: (Omit<CapturePicture, "shows"> & { shows?: Rect })[] };

/** A capture without the part a picture shows, as older ones are, shows all of it. */
const withParts = (c: SentCapture): Capture => ({ ...c, pictures: c.pictures.map((p) => ({ ...p, shows: p.shows ?? { x: 0, y: p.y, width: p.width, height: p.height } })) });

const key = (site: string) => [...siteKey(site), "captures"];
const path = (site: string, id: string, rest = "") => sitePath(site, `/captures/${encodeURIComponent(id)}${rest}`);

export const useCaptures = (site: string) => useQuery({ queryKey: key(site), queryFn: async () => {
  const { items, days } = await apiFetch<{ items: SentCapture[]; days: number }>(sitePath(site, "/captures"));
  return { items: items.map(withParts), days };
} });
export const useCapture = (site: string, id: string) => useQuery({ queryKey: [...key(site), id], retry: false, queryFn: async () => withParts(await apiFetch<SentCapture>(path(site, id))) });

export function useTakePicture(site: string, environment: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (b: CaptureAsk) => post<SiteJob<{ shot: string }>>(environmentPath(site, environment, "/captures"), b),
    onSuccess: () => void qc.invalidateQueries({ queryKey: key(site) }),
  });
}

export const pictureAddress = (site: string, id: string, number: number) => `${BASE_URL}${path(site, id, `/pictures/${number}`)}`;
export const downloadPictures = (site: string, id: string) => (signal?: AbortSignal) => apiFetchRaw(path(site, id, "/download"), { signal });
export const downloadPicture = (site: string, id: string, number: number) => (signal?: AbortSignal) => apiFetchRaw(path(site, id, `/pictures/${number}`), { signal });

export function useDeleteCapture(site: string) {
  const qc = useQueryClient();
  const refresh = () => qc.invalidateQueries({ queryKey: key(site) });
  return {
    refresh,
    remove: useMutation({ mutationFn: (id: string) => send("DELETE", path(site, id)), onSuccess: () => void refresh() }),
    restore: (id: string) => post(path(site, id, "/restore")),
  };
}

/** What can be clicked or filled in on a page. */
export const usePageElements = (site: string, environment: string, ask: { path: string; size?: string; width?: number }, enabled: boolean) =>
  useQuery({ queryKey: [...siteKey(site), "elements", environment, ask], enabled, retry: false, staleTime: 60_000, queryFn: () => apiFetch<Places>(environmentPath(site, environment, `/page-elements${query({ ...ask })}`)) });

export interface CaptureAccount {
  /** The environment signs people in through its application. */
  needed: boolean;
  confirmed: boolean;
  email: string;
  name: string;
  signed_in: boolean;
  /** Where to sign in and confirm. */
  address: string;
}

const accountPath = (site: string, environment: string) => environmentPath(site, environment, "/capture-account");
/** Read again when the person comes back: they sign in on another tab. */
export const useCaptureAccount = (site: string, environment: string) =>
  useQuery({ queryKey: [...siteKey(site), "capture-account", environment], staleTime: 0, refetchOnWindowFocus: "always", queryFn: () => apiFetch<CaptureAccount>(accountPath(site, environment)) });
export function useForgetAccount(site: string, environment: string) {
  const qc = useQueryClient();
  return useMutation({ mutationFn: () => send("DELETE", accountPath(site, environment)), onSuccess: () => void qc.invalidateQueries({ queryKey: [...siteKey(site), "capture-account"] }) });
}

/** Puts a picture into the person's own files. */
export async function savePicture(site: string, capture: Capture, number: number, to: { folder: string; name: string; user: string }): Promise<string> {
  const read = async (res: Response) => {
    if (res.ok) return res;
    const body = await res.json().catch(() => ({}));
    throw new Error(body.detail ?? body.error ?? res.statusText);
  };
  const picture = await read(await downloadPicture(site, capture.id, number)());
  const form = new FormData();
  Object.entries({ scope: "user", scope_id: to.user, path: to.folder, display_name: to.name, description: `${capture.path} of ${site}, ${capture.environment}, release ${capture.release}` }).forEach(([k, v]) => form.append(k, v));
  form.append("file", new File([await picture.blob()], to.name, { type: capture.pictures[number - 1]?.content_type }));
  return ((await (await read(await resourceFetchRaw("", { method: "POST", body: form }))).json()) as { id: string }).id;
}
