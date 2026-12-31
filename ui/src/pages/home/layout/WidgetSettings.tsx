import { useId, type ReactNode } from "react";
import { ArrowDown, ArrowUp, RotateCcw, Trash2, type LucideIcon } from "lucide-react";

import type { ProjectSummary } from "@/api/portal/hooks/projects";
import { useSavedReports } from "@/api/portal/hooks/savedReports";
import { Button } from "@/components/ui/button";
import { SEGMENT, SEGMENTS } from "@/components/ui/segments";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { TickLine } from "@/components/ui/tick-line";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import type { Choice, Setting, Settings, SettingValue, Width } from "../widgets/contract";
import { choicesFor, specOf, type Item } from "./arrangement";
import { WIDTHS } from "./place";

const WIDTH_NAMES: Record<Width, string> = { 2: "Third", 3: "Half", 4: "Two thirds", 6: "Full" };

export interface SettingsActions {
  onSetting: (key: string, value: SettingValue) => void;
  onWidth: (width: Width) => void;
  onStep: (by: -1 | 1) => void;
  onReset: () => void;
  onRemove: () => void;
}

export interface SettingsProps extends SettingsActions {
  item: Item;
  settings: Settings;
  /** The choices the widget offers now. */
  offers: (setting: string, choice?: string | number) => boolean;
  projects: ProjectSummary[] | undefined;
  changed: boolean;
  first: boolean;
  last: boolean;
  /** A phone has one column, so there is no width to choose. */
  phone: boolean;
}

/** Everything that can be set on one widget, and what can be done with it. */
export function WidgetSettings(p: SettingsProps) {
  const spec = specOf(p.item.kind);
  const portal = usePortalAccess();
  return (
    <>
      <div className="grid min-h-0 flex-1 content-start gap-3 overflow-y-auto px-4 pt-1 pb-3.5 max-md:px-0">
        {spec?.settings.filter((s) => p.offers(s.key)).map((s) => (
          <SettingField key={s.key} setting={s} value={p.settings[s.key]!} choices={choicesFor(s, portal).filter((c) => p.offers(s.key, c.value))} projects={p.projects} onChange={(v) => p.onSetting(s.key, v)} />
        ))}
        {!p.phone && <WidthField value={p.item.width} onChange={p.onWidth} />}
      </div>
      <div className="grid border-t p-1.5 max-md:-mx-1.5 max-md:px-0">
        <Act icon={ArrowUp} off={p.first} onPress={() => p.onStep(-1)}>Move up</Act>
        <Act icon={ArrowDown} off={p.last} onPress={() => p.onStep(1)}>Move down</Act>
        <Act icon={RotateCcw} off={!p.changed} note={p.changed ? undefined : "Has its default settings"} onPress={p.onReset}>Reset this widget</Act>
        <Act icon={Trash2} destructive onPress={p.onRemove}>Remove from Home</Act>
      </div>
    </>
  );
}

/** It stays in reach while it is off, so that the reason is read. */
function Act({ icon: Icon, off = false, note, destructive = false, onPress, children }: { icon: LucideIcon; off?: boolean; note?: string; destructive?: boolean; onPress: () => void; children: ReactNode }) {
  return (
    <Button type="button" variant="ghost" aria-disabled={off || undefined} onClick={off ? undefined : onPress} className={cn("justify-start gap-2.5 px-2.5 font-normal", destructive && "text-destructive", off && "hover:bg-transparent")}>
      <Icon aria-hidden className={destructive ? undefined : "text-muted-foreground"} />
      {children}
      {note && <span className="ml-auto text-xs text-muted-foreground">{note}</span>}
    </Button>
  );
}

interface FieldProps {
  setting: Setting;
  value: SettingValue;
  choices: Choice[];
  projects: ProjectSummary[] | undefined;
  onChange: (value: SettingValue) => void;
}

function SettingField({ setting, value, choices, projects, onChange }: FieldProps) {
  switch (setting.type) {
    case "on": return <TickLine className={TICK} label={setting.label} checked={value === true} onTurn={onChange} />;
    case "kinds": return <Kinds label={setting.label} value={value as string[]} choices={choices} onChange={onChange} />;
    case "project": return <ProjectField label={setting.label} value={String(value)} projects={projects} onChange={onChange} />;
    case "report": return <ReportField label={setting.label} value={String(value)} onChange={onChange} />;
    case "count": return <Segments label={setting.label} value={value} choices={choices} onChange={onChange} />;
    default: return choices.length === 2
      ? <Segments label={setting.label} value={value} choices={choices} onChange={onChange} />
      : <PickField label={setting.label} value={String(value)} choices={choices.map((c) => ({ value: String(c.value), label: c.label }))} onChange={onChange} />;
  }
}

const NAME = "font-medium";

function Segments({ label, value, choices, onChange }: { label: string; value: SettingValue; choices: Choice[]; onChange: (v: SettingValue) => void }) {
  const id = useId();
  return (
    <div className="grid gap-1.5">
      <span id={id} className={NAME}>{label}</span>
      <div role="group" aria-labelledby={id} className={cn(SEGMENTS, "w-full flex-nowrap")}>
        {choices.map((c) => (
          <Button key={c.value} type="button" variant="ghost" aria-pressed={c.value === value} onClick={() => onChange(c.value)} className={cn(SEGMENT, "flex-1 px-1 aria-pressed:bg-selected aria-pressed:text-link max-md:min-w-0")}>{c.label}</Button>
        ))}
      </div>
    </div>
  );
}

/** A choice without a value, such as "Any status", since a select has no empty value. */
const ANY = "any";

function PickField({ label, value, choices, onChange }: { label: string; value: string; choices: { value: string; label: string }[]; onChange: (v: string) => void }) {
  const id = useId();
  return (
    <div className="grid gap-1.5">
      <span id={id} className={NAME}>{label}</span>
      <Select value={value || ANY} onValueChange={(v) => onChange(v === ANY ? "" : v)}>
        <SelectTrigger aria-labelledby={id} className="w-full"><SelectValue /></SelectTrigger>
        <SelectContent>{choices.map((c) => <SelectItem key={c.value} value={c.value || ANY}>{c.label}</SelectItem>)}</SelectContent>
      </Select>
    </div>
  );
}

/** One of the saved reports that the person opens (#3739). */
function ReportField({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) {
  const reports = useSavedReports().data ?? [];
  const gone = value && !reports.some((r) => r.id === value) ? [{ value, label: "Report no longer available" }] : [];
  return <PickField label={label} value={value} choices={[{ value: "", label: "Select a report" }, ...gone, ...reports.map((r) => ({ value: r.id, label: r.name }))]} onChange={onChange} />;
}

/** One project, or any. One the person can no longer open is not named. */
function ProjectField({ label, value, projects = [], onChange }: { label: string; value: string; projects?: ProjectSummary[]; onChange: (v: string) => void }) {
  const choices = projects.filter((p) => p.status === "active" || p.id === value).map((p) => ({ value: p.id, label: p.name }));
  const gone = value && !choices.some((c) => c.value === value) ? [{ value, label: "Project no longer available" }] : [];
  return <PickField label={label} value={value} choices={[{ value: "", label: "Any project" }, ...gone, ...choices]} onChange={onChange} />;
}

const TICK = "min-h-7 max-md:min-h-11";

function Kinds({ label, value, choices, onChange }: { label: string; value: string[]; choices: Choice[]; onChange: (v: string[]) => void }) {
  const flip = (kind: string, on: boolean) => {
    const next = on ? [...value, kind] : value.filter((v) => v !== kind);
    if (choices.some((c) => next.includes(String(c.value)))) onChange(next);
    else toast({ text: "At least one kind stays selected." });
  };
  return (
    <fieldset>
      <legend className={NAME}>{label}</legend>
      <div className="mt-1 grid grid-cols-2 gap-x-2.5">
        {choices.map((c) => <TickLine key={c.value} className={TICK} label={c.label} checked={value.includes(String(c.value))} onTurn={(on) => flip(String(c.value), on)} />)}
      </div>
    </fieldset>
  );
}

function WidthField({ value, onChange }: { value: Width; onChange: (width: Width) => void }) {
  return (
    <div className="grid gap-1.5">
      <span className={NAME}>Width</span>
      <div role="group" aria-label="Width" className="grid grid-cols-4 gap-1.5">
        {WIDTHS.map((w) => (
          <Button key={w} type="button" variant="outline" aria-pressed={value === w} onClick={() => onChange(w)} className="group h-auto min-w-0 flex-col gap-1 px-0.5 pt-1.5 pb-1 text-xs font-normal aria-pressed:border-primary aria-pressed:bg-selected aria-pressed:font-semibold aria-pressed:text-link">
            <span aria-hidden className="block h-4 w-9 overflow-hidden rounded-xs border border-input group-aria-pressed:border-primary"><span className="block h-full bg-input group-aria-pressed:bg-primary" style={{ width: `${(w / 6) * 100}%` }} /></span>
            {WIDTH_NAMES[w]}
          </Button>
        ))}
      </div>
    </div>
  );
}
