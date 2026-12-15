import { useState } from "react";
import type { CaptureAccessibility, CaptureBody, CaptureImpact, CaptureLoaded, CapturePicture } from "@/api/portal/hooks/siteContent";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

// A capture's screen of a chosen width (#3075), and what it reports beside
// its picture: the files the page loaded, where the steps left it (#3075),
// and what the accessibility rules found (#3076).

export const MIN_WIDTH = 320;
export const MAX_WIDTH = 2560;
export const MIN_HEIGHT = 480;
export const MAX_HEIGHT = 2000;

export interface ScreenSize {
  width: string;
  height: string;
}

export const OPENING_SCREEN: ScreenSize = { width: "", height: "" };

/** A whole number typed in a field, or undefined for an empty or unreadable one. */
function count(text: string): number | undefined {
  const t = text.trim();
  return /^\d+$/.test(t) ? Number(t) : undefined;
}

/** What is wrong with a screen's size as typed, or "" for nothing. */
export function screenError(s: ScreenSize): string {
  const width = count(s.width);
  if (width === undefined || width < MIN_WIDTH || width > MAX_WIDTH) return `Width must be from ${MIN_WIDTH} to ${MAX_WIDTH} px.`;
  if (s.height.trim() === "") return "";
  const height = count(s.height);
  if (height === undefined || height < MIN_HEIGHT || height > MAX_HEIGHT) return `Height must be from ${MIN_HEIGHT} to ${MAX_HEIGHT} px.`;
  return "";
}

/** A screen's size as the capture route takes it. */
export function screenBody(s: ScreenSize): Pick<CaptureBody, "width" | "height"> {
  const height = count(s.height);
  return { width: count(s.width), ...(height !== undefined ? { height } : {}) };
}

/** WidthFields are a screen's width and height, typed. */
export function WidthFields({ size, onChange }: { size: ScreenSize; onChange: (s: ScreenSize) => void }) {
  const error = size.width.trim() === "" ? "" : screenError(size);
  return (
    <div className="space-y-1">
      <div className="flex flex-wrap items-start gap-4">
        <div className="space-y-1">
          <Label htmlFor="capture-screen-width">Width (px)</Label>
          <Input id="capture-screen-width" inputMode="numeric" className="w-32" aria-invalid={error.startsWith("Width") || undefined} value={size.width} onChange={(e) => onChange({ ...size, width: e.target.value })} />
          <p className="text-xs text-muted-foreground">
            {MIN_WIDTH} to {MAX_WIDTH}
          </p>
        </div>
        <div className="space-y-1">
          <Label htmlFor="capture-screen-height">Height (px), optional</Label>
          <Input id="capture-screen-height" inputMode="numeric" className="w-40" aria-invalid={error.startsWith("Height") || undefined} value={size.height} onChange={(e) => onChange({ ...size, height: e.target.value })} />
          <p className="text-xs text-muted-foreground">
            {MIN_HEIGHT} to {MAX_HEIGHT}. Left empty, a desktop's.
          </p>
        </div>
      </div>
      {error && (
        <p className="text-sm text-destructive" role="alert">
          {error}
        </p>
      )}
    </div>
  );
}

export interface Reports {
  accessibility: boolean;
  loaded: boolean;
  keepScroll: boolean;
}

export const OPENING_REPORTS: Reports = { accessibility: false, loaded: false, keepScroll: false };

/** What a capture is asked to report, as its route takes it; nothing when none is. */
export function reportsBody(r: Reports): Pick<CaptureBody, "accessibility" | "loaded" | "keep_scroll"> {
  return {
    ...(r.accessibility ? { accessibility: true } : {}),
    ...(r.loaded ? { loaded: true } : {}),
    ...(r.keepScroll ? { keep_scroll: true } : {}),
  };
}

const REPORTS: { key: keyof Reports; label: string; note: string }[] = [
  { key: "accessibility", label: "Accessibility problems", note: "Missing labels, low contrast, skipped headings and other problems a rule can find. Takes a few seconds longer." },
  { key: "loaded", label: "Files the page loaded", note: "Each file's address and status, and the image each picture chose." },
  { key: "keepScroll", label: "Keep the page where the steps leave it", note: "Otherwise the picture starts at the top of the page." },
];

/** ReportFields are what a capture also reports. */
export function ReportFields({ reports, onChange }: { reports: Reports; onChange: (r: Reports) => void }) {
  return (
    <fieldset className="space-y-2">
      <legend className="text-xs font-medium text-muted-foreground">Also report</legend>
      {REPORTS.map((r) => (
        <label key={r.key} className="flex items-start gap-2 text-sm">
          <input type="checkbox" className="mt-1" checked={reports[r.key]} onChange={(e) => onChange({ ...reports, [r.key]: e.target.checked })} />
          <span>
            {r.label}
            <span className="block text-xs text-muted-foreground">{r.note}</span>
          </span>
        </label>
      ))}
    </fieldset>
  );
}

/** "scrolled 2,310 px down", or "" for a picture at the top. */
export function scrolledLine(y: number | undefined): string {
  return y && y > 0 ? `scrolled ${y.toLocaleString("en-US")} px down` : "";
}

/** LoadedFiles lists the files a page loaded and the file each image chose. */
export function LoadedFiles({ loaded }: { loaded: CaptureLoaded }) {
  const head = loaded.total === 1 ? "1 file loaded" : `${loaded.total} files loaded`;
  return (
    <details className="text-sm" data-testid="capture-loaded">
      <summary className="cursor-pointer">{loaded.files.length < loaded.total ? `${head}, the first ${loaded.files.length} listed` : head}</summary>
      <ul className="mt-1 list-disc space-y-0.5 pl-5">
        {loaded.files.map((f) => (
          <li key={f.url} className="break-all">
            <span className="font-mono">{f.url}</span> {f.status}
          </li>
        ))}
      </ul>
      {loaded.images.length > 0 && (
        <p className="mt-1 break-all text-xs text-muted-foreground">
          Pictures chose:{" "}
          {loaded.images.map((i, n) => (
            <span key={`${i.image}-${n}`}>
              {n > 0 ? "; " : ""}
              <span className="font-mono">{i.url}</span> for <span className="font-mono">{i.image}</span>
            </span>
          ))}
        </p>
      )}
    </details>
  );
}

const IMPACTS: CaptureImpact[] = ["critical", "serious", "moderate", "minor"];

const IMPACT_NAMES: Record<CaptureImpact, string> = { critical: "Critical", serious: "Serious", moderate: "Moderate", minor: "Minor" };

const IMPACT_BADGES: Record<CaptureImpact, "danger" | "warning" | "muted"> = { critical: "danger", serious: "danger", moderate: "warning", minor: "muted" };

/** "2 serious, 1 moderate, 1 minor": the totals by impact, most severe first. */
function byImpact(a: CaptureAccessibility): string {
  return IMPACTS.filter((i) => (a.by_impact[i] ?? 0) > 0)
    .map((i) => `${a.by_impact[i]} ${i}`)
    .join(", ");
}

/** The line under the heading: how many problems, and how many at each impact. */
export function accessibilityLine(a: CaptureAccessibility, screen?: string): string {
  const totals = byImpact(a);
  if (a.problems.length < a.total) return `The first ${a.problems.length} of ${a.total} problems · ${totals}`;
  return `${a.total === 1 ? "1 problem" : `${a.total} problems`}${screen ? ` on ${screen}` : ""} · ${totals}`;
}

/** A size as a tab names it: "Phone", or "1100 px". */
function screenName(size: string): string {
  const px = /^(\d+)px$/.exec(size);
  return px ? `${px[1]} px` : size.charAt(0).toUpperCase() + size.slice(1);
}

/** The pictures that report a check: the first of each size. */
function checked(pictures: CapturePicture[]): (CapturePicture & { accessibility: CaptureAccessibility })[] {
  return pictures.filter((p): p is CapturePicture & { accessibility: CaptureAccessibility } => p.y === 0 && p.accessibility !== undefined);
}

/** AccessibilityCard is what the rules found on the page, a tab for each size when there are several. */
export function AccessibilityCard({ pictures }: { pictures: CapturePicture[] }) {
  const sizes = checked(pictures);
  const [shown, setShown] = useState(sizes[0]?.size ?? "");
  const current = sizes.find((p) => p.size === shown) ?? sizes[0];
  if (!current) return null;
  const several = sizes.length > 1;
  return (
    <section className="min-w-0 space-y-3 rounded-lg border p-4" aria-labelledby="capture-accessibility" data-testid="capture-accessibility">
      <h3 id="capture-accessibility" className="font-semibold">
        Accessibility
      </h3>
      {several && (
        <SegmentedControl
          label="Accessibility of"
          value={current.size}
          onChange={setShown}
          options={sizes.map((p) => ({ value: p.size, label: `${screenName(p.size)} · ${p.accessibility.total}`, text: `${screenName(p.size)} · ${p.accessibility.total}` }))}
          className="flex-wrap"
        />
      )}
      <Findings found={current.accessibility} screen={several ? current.size : undefined} />
    </section>
  );
}

function Findings({ found, screen }: { found: CaptureAccessibility; screen?: string }) {
  if (found.error) return <p className="text-sm text-muted-foreground">{found.error} The picture was drawn.</p>;
  if (found.total === 0) {
    return (
      <div className="space-y-1 text-sm">
        <p>No problems found by the rules.</p>
        <p className="text-muted-foreground">Some things a rule can't judge, such as whether a picture's text says what it shows. See the launch checklist in Knowledge.</p>
      </div>
    );
  }
  return (
    <>
      <p className="text-sm text-muted-foreground" data-testid="accessibility-line">
        {accessibilityLine(found, screen)}
      </p>
      <ul className="divide-y">
        {found.problems.map((p) => (
          <li key={p.rule} className="space-y-1 py-3 first:pt-0" data-testid={`problem-${p.rule}`}>
            <p className="flex flex-wrap items-center gap-2">
              <Badge variant={IMPACT_BADGES[p.impact] ?? "muted"}>
                {IMPACT_NAMES[p.impact] ?? p.impact}
              </Badge>
              <span className="font-medium">{p.help}</span>
            </p>
            <p className="text-xs text-muted-foreground">
              <span className="font-mono">{p.rule}</span> · {p.elements === 1 ? "1 element" : `${p.elements} elements`}
            </p>
            <ul className="space-y-0.5 pl-4 text-xs">
              {p.selectors.map((s, i) => (
                <li key={`${s}-${i}`} className="break-all font-mono">
                  {s}
                </li>
              ))}
            </ul>
          </li>
        ))}
      </ul>
    </>
  );
}
