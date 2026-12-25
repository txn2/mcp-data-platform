import type { Capture, CaptureAsk, CaptureStep, Rect, ScreenSize } from "@/api/sites/captures";

// What the form for a picture holds, and what is sent of it (#3385).

export const SIZES: Record<ScreenSize, { word: string; width: number }> = { phone: { word: "Phone", width: 390 }, tablet: { word: "Tablet", width: 820 }, desktop: { word: "Desktop", width: 1280 } };
export const ALL: ScreenSize[] = ["phone", "tablet", "desktop"];
export const MOST_STEPS = 10;

export type StepKind = "click" | "wait_for" | "fill";
export interface FormStep {
  /** Tells the steps apart while they are moved and removed. */
  key: number;
  kind: StepKind;
  selector: string;
  value: string;
}

export interface CaptureForm {
  path: string;
  screen: ScreenSize | "all" | "width";
  width: number | null;
  height: number | null;
  dark: boolean;
  full: boolean;
  accessibility: boolean;
  steps: FormStep[];
  keep: boolean;
  of: "page" | "element" | "area";
  element: string;
  area: { [K in keyof Rect]: number | null };
  loaded: boolean;
  writes: boolean;
  format: "png" | "jpeg";
  quality: number | null;
  outputWidth: number | null;
}

export const NEW_FORM: CaptureForm = {
  path: "/", screen: "phone", width: 1024, height: null, dark: false, full: false, accessibility: true, steps: [], keep: false, of: "page", element: "", area: { x: 0, y: 0, width: 200, height: 200 }, loaded: false, writes: false, format: "png", quality: 80, outputWidth: null,
};

const stepOf = ({ kind, selector, value }: FormStep): CaptureStep => (kind === "fill" ? { fill: selector, value } : kind === "click" ? { click: selector } : { wait_for: selector });

function screenOf(f: CaptureForm): Pick<CaptureAsk, "size" | "sizes" | "width" | "height"> {
  if (f.screen === "all") return { sizes: ALL };
  return f.screen === "width" ? { width: f.width!, height: f.height ?? 800 } : { size: f.screen };
}

function partOf(f: CaptureForm): Pick<CaptureAsk, "clip" | "clip_selector" | "full_page"> {
  if (f.of === "element") return { clip_selector: f.element };
  return f.of === "area" ? { clip: f.area as Rect } : { full_page: f.full || undefined };
}

/** What is asked of the server. What was not changed is left out. */
export const askOf = (f: CaptureForm): CaptureAsk => ({
  path: f.path, ...screenOf(f), ...partOf(f), color_scheme: f.dark ? "dark" : "light", accessibility: f.accessibility, ...(f.steps.length > 0 && { steps: f.steps.map(stepOf), keep_scroll: f.keep || undefined }),
  loaded: f.loaded || undefined, allow_writes: f.writes || undefined, output_width: f.outputWidth ?? undefined, ...(f.format === "jpeg" && { format: "jpeg" as const, quality: f.quality ?? undefined }),
});

const readStep = (s: CaptureStep, key: number): FormStep => {
  if ("fill" in s) return { key, kind: "fill", selector: s.fill, value: s.value ?? "" };
  return "click" in s ? { key, kind: "click", selector: s.click, value: "" } : { key, kind: "wait_for", selector: s.wait_for, value: "" };
};

const screenAsked = (a: CaptureAsk): CaptureForm["screen"] => (a.sizes?.length ? "all" : a.width ? "width" : (a.size ?? "desktop"));

function partAsked(a: CaptureAsk): Pick<CaptureForm, "of" | "element" | "area"> {
  if (a.clip_selector) return { of: "element", element: a.clip_selector, area: NEW_FORM.area };
  return { of: a.clip ? "area" : "page", element: "", area: a.clip ?? NEW_FORM.area };
}

/** The form as it was for a picture that exists, to take another like it. */
export const formOf = ({ asked: a }: Pick<Capture, "asked">): CaptureForm => ({
  ...partAsked(a), path: a.path, screen: screenAsked(a), width: a.width ?? NEW_FORM.width, height: a.height ?? null, dark: a.color_scheme === "dark", steps: (a.steps ?? []).map(readStep),
  full: a.full_page === true, accessibility: a.accessibility === true, keep: a.keep_scroll === true, loaded: a.loaded === true, writes: a.allow_writes === true,
  format: a.format === "jpeg" ? "jpeg" : "png", quality: a.quality ?? NEW_FORM.quality, outputWidth: a.output_width ?? null,
});

/** How many of the options that are closed at first were changed. */
export const changedOptions = (f: CaptureForm): number =>
  [f.steps.length > 0, f.keep, f.of !== "page", f.loaded, f.writes, f.format !== "png", f.outputWidth !== null].filter(Boolean).length;

export const sizeWord = (size: string): string => (size in SIZES ? SIZES[size as ScreenSize].word : `${size} pixels wide`);

/** "/news/may" for "https://www.example.com/news/may" or "news/may". */
export function pageAddress(text: string): string {
  const path = text.trim().replace(/^https?:\/\/[^/]+/i, "") || "/";
  const full = path.startsWith("/") ? path : `/${path}`;
  return full.length <= 2048 && !/\s/.test(full) ? full : "";
}
