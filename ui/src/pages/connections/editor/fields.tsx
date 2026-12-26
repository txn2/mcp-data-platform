import * as React from "react";

import { CheckField, ListField } from "@/components/ui/choice-field";
import { DurationField, NumberField, SizeField } from "@/components/ui/quantity-field";
import { TextField } from "@/components/ui/text-field";
import { asText, lengthOf, secondsOf, textOf } from "./config";
import { useEditor } from "./context";

// Fields that hold one setting each, by its key.

type Bound<C extends React.ElementType> = Omit<React.ComponentProps<C>, "value" | "onChange"> & { k: string };

const numberOf = (value: unknown): number | null => (typeof value === "number" ? value : typeof value === "string" && /^\d+$/.test(value) ? Number(value) : null);

export function TextOf({ k, onLeave, ...field }: Bound<typeof TextField> & { /** Puts right what was pasted, once the field is left. */ onLeave?: (value: string) => void }) {
  const { config, set } = useEditor();
  const value = textOf(config, k);
  const box = <TextField {...field} value={value} onChange={(v) => set({ [k]: v })} />;
  return onLeave ? <div className="min-w-0" onBlur={() => value && onLeave(value)}>{box}</div> : box;
}

/** A value over the limit that is saved already works, and may stay until somebody changes it (#3476). There is no way back to it then. */
function useSavedOver(k: string, help: React.ReactNode) {
  const { connection, config, start } = useEditor();
  const over = connection?.over_limit?.find((o) => o.key === k);
  if (!over) return {};
  if (asText(config[k]) !== asText(start[k])) return { help: <>{help} <span className="block font-semibold text-warn">The previous value is above the limit of {over.most}. After you save, you cannot return to it.</span></> };
  return { max: undefined, help: <>{help} <span className="block font-semibold text-warn">The saved value is above the limit of {over.most}. It still works and is kept.</span></> };
}

export function NumberOf({ k, ...field }: Bound<typeof NumberField>) {
  const { config, set } = useEditor();
  return <NumberField {...field} {...useSavedOver(k, field.help)} value={numberOf(config[k])} onChange={(v) => set({ [k]: v })} />;
}

/** How long something may take, saved such as "30s". */
export function LengthOf({ k, ...field }: Bound<typeof DurationField>) {
  const { config, set } = useEditor();
  return <DurationField {...field} {...useSavedOver(k, field.help)} value={secondsOf(config[k])} onChange={(v) => set({ [k]: lengthOf(v) })} />;
}

/** A size, saved in bytes, or in the unit that `per` says. */
export function SizeOf({ k, per = 1, ...field }: Bound<typeof SizeField> & { per?: number }) {
  const { config, set } = useEditor();
  const held = numberOf(config[k]);
  return <SizeField {...field} {...useSavedOver(k, field.help)} value={held === null ? null : held * per} onChange={(v) => set({ [k]: v === null ? null : v / per })} />;
}

/** On or off. `usual` is what a connection does that says nothing about it. */
export function YesOf({ k, usual = false, ...field }: Bound<typeof CheckField> & { usual?: boolean }) {
  const { config, start, set } = useEditor();
  const was = start[k];
  const kept = (v: boolean) => (v === (was ?? usual) ? was : v === usual ? undefined : v);
  return <CheckField {...field} value={typeof config[k] === "boolean" ? config[k] : usual} onChange={(v) => set({ [k]: kept(v) })} />;
}

const USUAL = "-";

/** One of a few values. The one with "" is what a connection does that says nothing about it. */
export function ListOf({ k, options, onChange, ...field }: Omit<Bound<typeof ListField>, "options"> & { options: readonly (readonly [string, string])[]; onChange?: (value: string) => void }) {
  const { config, set } = useEditor();
  const change = onChange ?? ((v: string) => set({ [k]: v }));
  return (
    <ListField
      required
      {...field}
      value={textOf(config, k) || USUAL}
      onChange={(v) => change(v === USUAL ? "" : v)}
      options={options.map(([value, label]) => ({ value: value || USUAL, label }))}
    />
  );
}

/** Two short fields side by side where there is room. */
export const Pair = ({ children }: { children: React.ReactNode }) => <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-5 md:grid-cols-2">{children}</div>;

/** A group of settings under a heading. */
export function Group({ title, children }: { title?: string; children: React.ReactNode }) {
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-5 border-t pt-4 first:border-t-0 first:pt-0">
      {title && <h3 className="-mb-1.5 text-base font-semibold">{title}</h3>}
      {children}
    </div>
  );
}
