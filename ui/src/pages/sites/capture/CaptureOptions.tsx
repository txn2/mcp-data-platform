import { useRef } from "react";
import { Plus, X } from "lucide-react";

import { DEV } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { CheckField, ListField, RadioField, SegmentField } from "@/components/ui/choice-field";
import { NumberField } from "@/components/ui/quantity-field";
import { TextField } from "@/components/ui/text-field";
import { MOST_STEPS, type CaptureForm, type FormStep, type StepKind } from "./captureForm";
import { ElementField } from "./ElementField";

interface OptionsProps {
  site: string;
  environment: string;
  form: CaptureForm;
  set: (change: Partial<CaptureForm>) => void;
}

/** What most pictures do not need: steps before it, a part of the page, the file. */
export function CaptureOptions(props: OptionsProps) {
  const { site, environment, form: f, set } = props;
  const area = (k: keyof CaptureForm["area"], label: string, min: number, max: number) => <NumberField label={label} required unit="pixels" min={min} max={max} value={f.area[k]} onChange={(n) => set({ area: { ...f.area, [k]: n } })} />;
  return (
    <>
      <Steps {...props} />
      {f.steps.length > 0 && <CheckField label="Start at the current scroll position" help="Otherwise the screenshot starts at the top of the page." value={f.keep} onChange={(keep) => set({ keep })} />}
      <RadioField label="Capture" value={f.of} onChange={(of) => set({ of })} options={[{ value: "page", label: "Page" }, { value: "element", label: "Element", help: "For example, only the map." }, { value: "area", label: "An area", help: "You can also select an area in a finished screenshot." }]} under={{
        element: <ElementField label="Element" site={site} environment={environment} form={f} value={f.element} onChange={(element) => set({ element })} />,
        area: <div className="grid gap-3 sm:grid-cols-2">{area("x", "Distance from the left", 0, 10_000)}{area("y", "Distance from the top", 0, 50_000)}{area("width", "Width of the area", 1, 10_000)}{area("height", "Height of the area", 1, 10_000)}</div>,
      }} />
      <CheckField label="List all files loaded by the page" help="Files that do not load are always listed." value={f.loaded} onChange={(loaded) => set({ loaded })} />
      {environment === DEV && <CheckField label="Allow the page to save data" help="Data, such as an order, is stored in dev. Use test values that you can delete later." value={f.writes} onChange={(writes) => set({ writes })} />}
      <SegmentField label="File format" value={f.format} onChange={(format) => set({ format })} options={[{ value: "png", label: "PNG" }, { value: "jpeg", label: "JPEG" }]} />
      {f.format === "jpeg" && <NumberField label="Quality" required unit="percent" min={1} max={100} help="From 1 to 100. A lower value makes the file smaller." value={f.quality} onChange={(quality) => set({ quality })} />}
      <NumberField label="Output width" unit="pixels" min={16} max={4000} help="From 16 to 4,000. Leave empty to use the screen width." value={f.outputWidth} onChange={(outputWidth) => set({ outputWidth })} />
    </>
  );
}

const KINDS: { value: StepKind; label: string }[] = [{ value: "click", label: "Click" }, { value: "wait_for", label: "Wait for" }, { value: "fill", label: "Type in" }];

function Steps({ site, environment, form, set }: OptionsProps) {
  const next = useRef(form.steps.reduce((n, s) => Math.max(n, s.key), 0));
  const { steps } = form;
  const change = (at: number, to: Partial<FormStep>) => set({ steps: steps.map((s, i) => (i === at ? { ...s, ...to } : s)) });
  return (
    <fieldset className="grid gap-3">
      <legend className="mb-1.5 font-semibold">Steps before the screenshot</legend>
      {steps.length === 0 && <p className="text-muted-foreground">For example, click “Menu” to show the page with its menu open.</p>}
      {steps.map((s, i) => (
        <div key={s.key} className="grid gap-2 rounded-md border px-3 py-2.5">
          <ListField required label={`Step ${i + 1}`} value={s.kind} onChange={(kind) => change(i, { kind })} options={KINDS} />
          <ElementField label={`Element of step ${i + 1}`} site={site} environment={environment} form={form} value={s.selector} onChange={(selector) => change(i, { selector })} />
          {s.kind === "fill" && <TextField label={`Text of step ${i + 1}`} max={10_000} value={s.value} onChange={(value) => change(i, { value })} />}
          <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => set({ steps: steps.filter((x) => x !== s) })}><X aria-hidden />Remove step {i + 1}</Button>
        </div>
      ))}
      {steps.length >= MOST_STEPS
        ? <p className="text-muted-foreground">You can add up to 10 steps.</p>
        : <Button type="button" variant="outline" className="justify-self-start" onClick={() => set({ steps: [...steps, { key: ++next.current, kind: "click", selector: "", value: "" }] })}><Plus aria-hidden />Add step</Button>}
    </fieldset>
  );
}
