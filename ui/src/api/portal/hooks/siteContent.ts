import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ApiError, apiFetch, apiFetchRaw } from "../client";
import type { Site, SiteEnvironment } from "./sites";

// What a site serves besides its releases: the Resources folders behind its
// addresses (#2591), each environment's own folder there (#2956), the pages
// made from a folder's records (#2955), and a picture of a page (#2949).
// Re-exported by ./sites.

/** A Resources folder a site serves at an address on every environment. */
export interface SiteMedia {
  /** The address, normalized to "/media/". */
  prefix: string;
  scope: "global" | "user" | "persona" | "project";
  scope_id?: string;
  folder: string;
  /** The folder's records are pages the site's templates make (#2955); otherwise its files are served as they are. */
  content?: boolean;
  created_by: string;
  created_at: string;
}

/** The folder an environment serves at one of its site's addresses (#3162): its own, or the site's. */
export interface EnvironmentFolder extends Pick<SiteMedia, "prefix" | "scope" | "scope_id" | "folder"> {
  content: boolean;
  /** The environment serves it in place of the site's. */
  own: boolean;
}

/** A folder as a save names it. */
export type FolderBody = Pick<SiteMedia, "prefix" | "folder"> & { scope: SiteMedia["scope"] | ""; scope_id: string; content?: boolean };

/** Every field of a folder a save sends back, so the ones left alone keep theirs. */
export function folderBody(m: SiteMedia): FolderBody {
  return { prefix: m.prefix, scope: m.scope, scope_id: m.scope_id ?? "", folder: m.folder, content: m.content ?? false };
}

/** A content record that does not render. */
export interface ContentFailure {
  /** The file in the content folder, "" when no one record is at fault. */
  record: string;
  /** The site's file the error is in, when not the record. */
  file?: string;
  line?: number;
  message: string;
  since?: string;
}

/** How an environment's pages from content stand. */
export interface ContentStatus {
  records: number;
  pages: number;
  rendered_at?: string;
  failures: ContentFailure[];
}

/** The folder an environment serves at a prefix: its own, else the site's. */
export function folderAt(site: Pick<Site, "media">, env: Pick<SiteEnvironment, "media"> | undefined, prefix: string): SiteMedia | undefined {
  return env?.media?.find((m) => m.prefix === prefix) ?? site.media?.find((m) => m.prefix === prefix);
}

/** A folder as the server writes it in an approval: "global:news/live". */
export function folderLibrary(m: Pick<SiteMedia, "scope" | "scope_id" | "folder">): string {
  return m.scope_id ? `${m.scope}/${m.scope_id}:${m.folder}` : `${m.scope}:${m.folder}`;
}

/** One line of what a folder request changes: "/news/ from global:a to global:b". */
export interface FolderChange {
  prefix: string;
  from: string;
  to: string;
}

export function folderChanges(rendering: string | undefined): FolderChange[] {
  return (rendering ?? "").split("\n").flatMap((line) => {
    const m = /^(\S+) from (.+) to (.+)$/.exec(line);
    return m ? [{ prefix: m[1]!, from: m[2]!, to: m[3]! }] : [];
  });
}

export type CaptureSize = "phone" | "tablet" | "desktop";

/** One thing done on the page before its picture (#3029). */
export type CaptureStep = { click: string } | { wait_for: string } | { fill: string; value: string };

export type CaptureFormat = "png" | "jpeg" | "webp";

export interface CaptureBody {
  path: string;
  size?: CaptureSize;
  /** In place of size: one picture of each (#3006). */
  sizes?: CaptureSize[];
  full_page: boolean;
  /** Drawn with prefers-color-scheme: dark; light when absent (#3029). */
  color_scheme?: "light" | "dark";
  /** Crops the picture to the first element the CSS selector matches. */
  clip_selector?: string;
  /** Crops the picture to a region of the page, in CSS pixels. */
  clip?: { x: number; y: number; width: number; height: number };
  /** The picture's width in pixels, 16 to 4000; the screen's width when absent. */
  output_width?: number;
  format?: CaptureFormat;
  /** 1 to 100, for jpeg and webp. */
  quality?: number;
  /** At most ten, taken in order before the picture. */
  steps?: CaptureStep[];
  /** In place of size and sizes: the screen's width, 320 to 2560 (#3075). */
  width?: number;
  /** With width: the screen's height, 480 to 2000; a desktop's when absent. */
  height?: number;
  /** Draw the screen where the steps leave the page. */
  keep_scroll?: boolean;
  /** Also list the files the page loaded. */
  loaded?: boolean;
  /** Also run the accessibility rules (#3076). */
  accessibility?: boolean;
  /** On dev only: the page's writes to its own application's endpoints run as the caller (#3113), those to an endpoint at the platform's address as a visitor's (#3186). */
  allow_writes?: boolean;
}

/** A write a captured page made with allow_writes (#3113): never what it sent. */
export interface CaptureWrite {
  method: string;
  endpoint: string;
  status: number;
}

/** The files a captured page loaded (#3075), addresses without query values or tokens. */
export interface CaptureLoaded {
  files: { url: string; status: number }[];
  /** Every file loaded; files holds at most 200. */
  total: number;
  /** Each image on the screen and the file it chose. */
  images: { image: string; url: string }[];
  images_total: number;
}

export type CaptureImpact = "critical" | "serious" | "moderate" | "minor";

/** One rule a captured page breaks (#3076). */
export interface CaptureProblem {
  rule: string;
  impact: CaptureImpact;
  help: string;
  elements: number;
  /** The first few elements, as selectors. */
  selectors: string[];
}

/** What the accessibility rules found on a captured page (#3076). */
export interface CaptureAccessibility {
  /** At most 100, most severe first. */
  problems: CaptureProblem[];
  total: number;
  by_impact: Partial<Record<CaptureImpact, number>>;
  /** Set when the check could not run; the picture was still drawn. */
  error?: string;
}

/** One picture of a capture that returns several (#3006, #3066). */
export interface CapturePicture {
  /** phone, tablet or desktop, or a width's "1100px". */
  size: string;
  /** How far down the page the picture starts, in the page's pixels. */
  y: number;
  width: number;
  height: number;
  page_width: number;
  page_height: number;
  wider_than_screen: boolean;
  image: string;
  /** A size's own, on its first picture. */
  scroll_y?: number;
  loaded?: CaptureLoaded;
  accessibility?: CaptureAccessibility;
}

/** A page drawn as the person asking, and what was found drawing it. */
export interface SiteCapture {
  path: string;
  size: string;
  /** The picture's width and height in pixels when it was cropped or scaled (#3029), else the screen's. */
  width: number;
  height: number;
  page_width: number;
  wider_than_screen: boolean;
  cut_off?: boolean;
  status: number;
  not_found: boolean;
  failed: { url: string; status?: number; reason?: string }[];
  notes: string[];
  /** The picture, as a data URL; the first of several. */
  image: string;
  /** Each picture, when there are several. */
  pictures?: CapturePicture[];
  /** Where the steps left the page, in CSS pixels down (#3075). */
  scroll_y: number;
  loaded?: CaptureLoaded;
  accessibility?: CaptureAccessibility;
  /** The address the page was drawn at, the environment's own; empty when it has none (#3126). */
  drawn_at?: string;
  /** False when the page was still busy at the deadline and drawn as it stood (#3112). */
  settled?: boolean;
  /** Each write the page made with allow_writes (#3113). */
  writes?: CaptureWrite[];
}

export function useCaptureSite(site: string, environment: string) {
  return useMutation({
    mutationFn: (b: CaptureBody) =>
      apiFetch<SiteCapture>(`/sites/${encodeURIComponent(site)}/environments/${encodeURIComponent(environment)}/capture`, { method: "POST", body: JSON.stringify(b) }),
  });
}

/** The application account this person's captures of an environment are drawn as (#3006). */
export interface CaptureAccount {
  /** The environment signs people in through its application; the rest says nothing otherwise. */
  needed: boolean;
  confirmed: boolean;
  email: string;
  name: string;
  issuer: string;
  confirmed_at?: string;
  signed_in: boolean;
  /** Where to sign in and confirm the account. */
  address: string;
}

const accountPath = (site: string, environment: string) => `/sites/${encodeURIComponent(site)}/environments/${encodeURIComponent(environment)}/capture-account`;
const accountKey = (site: string, environment: string) => ["site-capture-account", site, environment];

/** Read again whenever the window is returned to: an account is confirmed in another tab. */
export function useCaptureAccount(site: string, environment: string) {
  return useQuery({
    queryKey: accountKey(site, environment),
    queryFn: () => apiFetch<CaptureAccount>(accountPath(site, environment)),
    staleTime: 0,
    refetchOnWindowFocus: "always",
  });
}

export function useRemoveCaptureAccount(site: string, environment: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const res = await apiFetchRaw(accountPath(site, environment), { method: "DELETE" });
      if (!res.ok) throw new ApiError(res.status, "The account could not be removed");
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: accountKey(site, environment) }),
  });
}
