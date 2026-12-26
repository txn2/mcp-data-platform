import type { ComponentProps, ReactNode } from "react";

import { NumberField } from "@/components/ui/quantity-field";
import { Setting, SettingsGroup } from "@/components/ui/settings-setting";
import { levelProblem, sayAmount, type Level, type LevelSpec } from "./levelWords";

export type SettingOf = Omit<ComponentProps<typeof Setting>, "children">;

/** The highest value measured now, as the server gives it with a section. */
export type Readings = Record<string, { value: number; of?: string } | undefined>;

const sayNow = (r: { value: number; of?: string } | undefined, unit: string) => r && `Current value: ${r.value === 0 ? "none" : sayAmount(Math.round(r.value * 10) / 10, unit)}${r.of ? ` in ${r.of}` : ""}.`;

interface LevelsProps {
  title: string;
  about?: ReactNode;
  specs: readonly LevelSpec[];
  value: (id: string) => Level;
  onChange: (id: string, level: Level) => void;
  setting: (id: string) => SettingOf;
  now?: Readings;
  children?: ReactNode;
}

/** When people are told: a warning and a critical value for each thing that is measured. */
export function Levels({ title, about, specs, value, onChange, setting, now, children }: LevelsProps) {
  return (
    <SettingsGroup title={title} about={about}>
      {specs.map((spec) => (
        <LevelRow key={spec.id} spec={spec} value={value(spec.id)} onChange={(l) => onChange(spec.id, l)} setting={{ ...setting(spec.id), now: sayNow(now?.[spec.id], spec.unit) }} />
      ))}
      {children}
    </SettingsGroup>
  );
}

function LevelRow({ spec, value, onChange, setting }: { spec: LevelSpec; value: Level; onChange: (level: Level) => void; setting: SettingOf }) {
  return (
    <div className="col-span-full border-t pt-3.5 first:border-t-0 first:pt-0">
      <Setting {...setting} wide>
        <LevelBoxes spec={spec} value={value} onChange={onChange} />
      </Setting>
    </div>
  );
}

/** The two boxes of one level, with what it is about. */
export function LevelBoxes({ spec, value, onChange }: { spec: LevelSpec; value: Level; onChange: (level: Level) => void }) {
  const { label, short, help, unit, max, low, decimals } = spec;
  const same = { min: decimals ? 0.1 : 1, max, unit, unitBelow: true, empty: "Off", decimals };
  return (
    <div role="group" aria-label={label} className="grid grid-cols-2 items-start gap-x-6 gap-y-1.5 @xl:grid-cols-[minmax(0,1fr)_9rem_9rem]">
      <div className="col-span-full grid gap-0.5 @xl:col-span-1">
        <span className="font-semibold">{label}</span>
        <span className="text-xs text-muted-foreground">{help}{low && " Lower values are worse."}</span>
      </div>
      <NumberField {...same} label={`Warning, ${short}`} short="Warn at" value={value.warn} onChange={(warn) => onChange({ ...value, warn })} />
      <NumberField {...same} label={`Critical, ${short}`} short="Critical at" also={(n) => levelProblem(spec, value.warn, n)} value={value.critical} onChange={(critical) => onChange({ ...value, critical })} />
    </div>
  );
}
