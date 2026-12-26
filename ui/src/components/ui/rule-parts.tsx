import * as React from "react";
import { Check, X } from "lucide-react";

import type { RuleEffect } from "@/lib/rule";
import { cn } from "@/lib/utils";

/** A button or a field that Tab reaches stays clear of the Save bar. */
export const CLEAR_OF_BAR = "[&_button]:scroll-mb-30 [&_input]:scroll-mb-30";

/** One of two or three short answers in a row of other things, so its name is read and not shown. */
export function RuleChoice<V extends string>({ label, value, options, onChange, className }: {
  label: string;
  value: V;
  options: { value: V; label: string }[];
  onChange: (value: V) => void;
  className?: string;
}) {
  const name = React.useId();
  return (
    <div role="radiogroup" aria-label={label} className={cn("flex w-fit max-w-full shrink-0 overflow-hidden rounded-md border border-input", className)}>
      {options.map((o) => (
        <label key={o.value} className="relative flex min-h-[calc(var(--control-height)-2px)] min-w-11 cursor-pointer items-center justify-center border-l border-l-border bg-card px-2.5 py-1.5 leading-tight text-balance text-soft-foreground first:border-l-0 has-checked:bg-selected has-checked:font-medium has-checked:text-link has-focus-visible:outline-2 has-focus-visible:outline-solid has-focus-visible:-outline-offset-2 has-focus-visible:outline-ring max-md:min-h-control">
          <input type="radio" name={name} className="sr-only" checked={o.value === value} onChange={() => onChange(o.value)} />
          {o.label}
        </label>
      ))}
    </div>
  );
}

/** Let through or kept out, by a sign as well as a color. */
export function RuleSign({ ok }: { ok: boolean }) {
  const Sign = ok ? Check : X;
  return <Sign aria-hidden className={cn("mt-0.5 size-3.5 shrink-0", ok ? "text-ok" : "text-muted-foreground")} />;
}

export const effectLabel = (effect: RuleEffect, open?: boolean) => (effect === "allow" ? "Allow" : open ? "Leave out" : "Deny");

export function RuleTag({ effect, open }: { effect: RuleEffect; open?: boolean }) {
  const Sign = effect === "allow" ? Check : X;
  return (
    <span className={cn("flex shrink-0 items-start gap-1 font-semibold", open ? "w-23" : "w-16", effect === "allow" ? "text-ok" : "text-destructive")}>
      <Sign aria-hidden className="mt-0.5 size-3.5 shrink-0" />
      {effectLabel(effect, open)}
    </span>
  );
}

export const CARD = "rounded-lg border bg-card px-3";
export const MINOR = "text-xs text-muted-foreground";

export function RuleHeading({ children, count }: { children: string; count?: number }) {
  return (
    <h3 className="text-base font-semibold">
      {children}
      {Boolean(count) && <span className="font-normal text-muted-foreground"> {count?.toLocaleString("en-US")}</span>}
    </h3>
  );
}
