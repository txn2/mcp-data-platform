import { Plus, X } from "lucide-react";
import type { CaptureBody, CaptureFormat, CaptureStep } from "@/api/portal/hooks/siteContent";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

// The options of a capture beyond its path, screen and length (#3029): the
// colors it is drawn in, what the picture is of, its format and width, and
// the steps taken on the page before it.

/** The most steps a capture takes, as the server holds it. */
export const MAX_STEPS = 10;

/** The quality a lossy picture is drawn at unless another is given. */
const DEFAULT_QUALITY = "80";

type Scheme = "light" | "dark";
type Subject = "page" | "element" | "area";
type StepAction = "click" | "wait_for" | "fill";

export interface StepRow {
  action: StepAction;
  selector: string;
  value: string;
}

export interface Look {
  scheme: Scheme;
  subject: Subject;
  selector: string;
  area: { x: string; y: string; width: string; height: string };
  format: CaptureFormat;
  quality: string;
  width: string;
  steps: StepRow[];
}

/** The look a dialog opens with: what Capture drew before it had options. */
export const OPENING_LOOK: Look = {
  scheme: "light",
  subject: "page",
  selector: "",
  area: { x: "0", y: "0", width: "", height: "" },
  format: "png",
  quality: DEFAULT_QUALITY,
  width: "",
  steps: [],
};

export const SCHEMES: { value: Scheme; label: string; text: string }[] = [
  { value: "light", label: "Light", text: "Light" },
  { value: "dark", label: "Dark", text: "Dark" },
];

const SUBJECTS: { value: Subject; label: string; text: string }[] = [
  { value: "page", label: "The page", text: "The page" },
  { value: "element", label: "One element", text: "One element" },
  { value: "area", label: "An area", text: "An area" },
];

const FORMATS: { value: CaptureFormat; label: string; text: string }[] = [
  { value: "png", label: "PNG", text: "PNG" },
  { value: "jpeg", label: "JPEG", text: "JPEG" },
  { value: "webp", label: "WebP", text: "WebP" },
];

const ACTIONS: { value: StepAction; text: string }[] = [
  { value: "click", text: "Click" },
  { value: "wait_for", text: "Wait for" },
  { value: "fill", text: "Fill" },
];

/** A whole number typed in a field, or undefined for an empty or unreadable one. */
function whole(text: string): number | undefined {
  const t = text.trim();
  if (t === "" || !/^-?\d+(\.\d+)?$/.test(t)) return undefined;
  return Number(t);
}

/** A step as the capture route takes it, or nothing for a step with no selector. */
function stepOf(row: StepRow): CaptureStep | undefined {
  const selector = row.selector.trim();
  if (!selector) return undefined;
  if (row.action === "fill") return { fill: selector, value: row.value };
  return row.action === "click" ? { click: selector } : { wait_for: selector };
}

/** What the picture is of, as the capture route takes it. */
function subjectBody(look: Look): Pick<CaptureBody, "clip_selector" | "clip"> {
  if (look.subject === "element") {
    const selector = look.selector.trim();
    return selector ? { clip_selector: selector } : {};
  }
  if (look.subject === "area") {
    const [x, y, width, height] = [look.area.x, look.area.y, look.area.width, look.area.height].map(whole);
    if (x === undefined || y === undefined || width === undefined || height === undefined) return {};
    return { clip: { x, y, width, height } };
  }
  return {};
}

/** The picture's format, quality and width, as the capture route takes them. */
function outputBody(look: Look): Pick<CaptureBody, "format" | "quality" | "output_width"> {
  const out: Pick<CaptureBody, "format" | "quality" | "output_width"> = {};
  if (look.format !== "png") {
    out.format = look.format;
    out.quality = whole(look.quality) ?? Number(DEFAULT_QUALITY);
  }
  const width = whole(look.width);
  if (width !== undefined) out.output_width = width;
  return out;
}

/**
 * lookBody is the options of a capture as its route takes them. An option
 * left as the dialog opened it is not sent, so a capture with none of them
 * set sends what it always sent.
 */
export function lookBody(look: Look): Partial<CaptureBody> {
  const steps = look.steps.map(stepOf).filter((s): s is CaptureStep => s !== undefined);
  return {
    ...(look.scheme === "dark" ? { color_scheme: "dark" as const } : {}),
    ...subjectBody(look),
    ...outputBody(look),
    ...(steps.length ? { steps } : {}),
  };
}

/** LookFields are the capture options below the screen and colors. */
export function LookFields({ look, onChange }: { look: Look; onChange: (l: Look) => void }) {
  return (
    <>
      <SubjectFields look={look} onChange={onChange} />
      <OutputFields look={look} onChange={onChange} />
      <StepFields steps={look.steps} onChange={(steps) => onChange({ ...look, steps })} />
    </>
  );
}

function SubjectFields({ look, onChange }: { look: Look; onChange: (l: Look) => void }) {
  const area = (key: keyof Look["area"], value: string) => onChange({ ...look, area: { ...look.area, [key]: value } });
  return (
    <div className="space-y-2">
      <p className="text-xs font-medium text-muted-foreground">Picture of</p>
      <SegmentedControl label="Picture of" value={look.subject} onChange={(subject) => onChange({ ...look, subject })} options={SUBJECTS} className="w-fit" />
      {look.subject === "element" && (
        <div className="flex flex-wrap items-center gap-2">
          <Label htmlFor="capture-selector">CSS selector</Label>
          <Input id="capture-selector" className="w-56 font-mono" placeholder=".hero" value={look.selector} onChange={(e) => onChange({ ...look, selector: e.target.value })} />
        </div>
      )}
      {look.subject === "area" && (
        <div className="flex flex-wrap items-end gap-2">
          {(["x", "y", "width", "height"] as const).map((key) => (
            <div key={key} className="space-y-1">
              <Label htmlFor={`capture-area-${key}`}>{{ x: "X", y: "Y", width: "Width", height: "Height" }[key]}</Label>
              <Input id={`capture-area-${key}`} inputMode="numeric" className="w-20" value={look.area[key]} onChange={(e) => area(key, e.target.value)} />
            </div>
          ))}
          <p className="pb-2 text-xs text-muted-foreground">CSS pixels from the top left of the page</p>
        </div>
      )}
    </div>
  );
}

function OutputFields({ look, onChange }: { look: Look; onChange: (l: Look) => void }) {
  const lossy = look.format !== "png";
  return (
    <div className="flex flex-wrap items-end gap-4">
      <div className="space-y-2">
        <p className="text-xs font-medium text-muted-foreground">Format</p>
        <SegmentedControl label="Format" value={look.format} onChange={(format) => onChange({ ...look, format })} options={FORMATS} />
      </div>
      {lossy && (
        <div className="space-y-1">
          <Label htmlFor="capture-quality">Quality</Label>
          <Input id="capture-quality" inputMode="numeric" className="w-20" value={look.quality} onChange={(e) => onChange({ ...look, quality: e.target.value })} />
        </div>
      )}
      <div className="space-y-1">
        <Label htmlFor="capture-width">Width of the picture (px)</Label>
        <Input id="capture-width" inputMode="numeric" className="w-32" placeholder="The screen's" value={look.width} onChange={(e) => onChange({ ...look, width: e.target.value })} />
      </div>
    </div>
  );
}

function StepFields({ steps, onChange }: { steps: StepRow[]; onChange: (s: StepRow[]) => void }) {
  const set = (i: number, row: StepRow) => onChange(steps.map((s, j) => (j === i ? row : s)));
  return (
    <fieldset className="space-y-2 rounded-md border p-3">
      <legend className="px-1 text-xs font-medium text-muted-foreground">Steps before the picture (up to {MAX_STEPS})</legend>
      {steps.map((row, i) => (
        <div key={i} className="flex flex-wrap items-center gap-2" data-testid={`capture-step-${i + 1}`}>
          <span className="w-5 text-sm text-muted-foreground">{i + 1}</span>
          <select
            className="h-9 w-28 rounded-md border bg-background px-2 text-sm"
            aria-label={`Step ${i + 1}`}
            value={row.action}
            onChange={(e) => set(i, { ...row, action: e.target.value as StepAction })}
          >
            {ACTIONS.map((a) => (
              <option key={a.value} value={a.value}>
                {a.text}
              </option>
            ))}
          </select>
          <Input className="min-w-36 flex-1 font-mono" aria-label={`Step ${i + 1} selector`} placeholder="#open-menu" value={row.selector} onChange={(e) => set(i, { ...row, selector: e.target.value })} />
          {row.action === "fill" && <Input className="w-32" aria-label={`Step ${i + 1} text`} value={row.value} onChange={(e) => set(i, { ...row, value: e.target.value })} />}
          <Button type="button" variant="ghost" size="icon" aria-label={`Remove step ${i + 1}`} onClick={() => onChange(steps.filter((_, j) => j !== i))}>
            <X className="h-4 w-4" aria-hidden />
          </Button>
        </div>
      ))}
      <Button type="button" variant="ghost" size="sm" disabled={steps.length >= MAX_STEPS} onClick={() => onChange([...steps, { action: "click", selector: "", value: "" }])}>
        <Plus className="h-4 w-4" aria-hidden />
        Add step
      </Button>
    </fieldset>
  );
}
