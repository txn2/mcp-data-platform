import * as React from "react";
import { Lock } from "lucide-react";

import { cn } from "@/lib/utils";
import { Button } from "./button";
import { SectionContext } from "./settings-section";

/** Settings that belong together, under a title of their own. */
export function SettingsGroup({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-5 border-t pt-4">
      <h2 className="text-base font-semibold">{title}</h2>
      {children}
    </section>
  );
}

/**
 * One setting: its field, how things are now, and the way back to the usual
 * value. Where nobody can change it here, its value is text, since a field
 * that does nothing looks broken.
 */
export function Setting({ id, label, says, now, usual, fromFile, children }: {
  /** The one it has in the list of what changed, and in the search. */
  id: string;
  label: string;
  /** The value in words, for when it cannot be changed: "On", "Stored", "Nobody". */
  says: string;
  /** How things are today, beside the choice: "7 wait now." */
  now?: string;
  /** The value most have, left out while this is it. */
  usual?: { says: string; onUse: () => void };
  /** The configuration file sets it, so it cannot be changed here. */
  fromFile?: boolean;
  children: React.ReactNode;
}) {
  const { still, changed } = React.useContext(SectionContext);
  const box = React.useRef<HTMLDivElement>(null);
  if (still || fromFile) {
    return (
      <div data-setting={id} tabIndex={-1} className="grid gap-0.5 outline-none">
        <span className="font-semibold">{label}</span>
        <span className="wrap-anywhere whitespace-pre-line">{says}</span>
        {fromFile && <span className="text-xs text-muted-foreground"><Lock aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />Set in the configuration file. Only someone who installs this platform can change it.</span>}
      </div>
    );
  }
  const put = () => {
    usual?.onUse();
    // The button goes away once the value is the usual one.
    box.current?.querySelector<HTMLElement>("input, textarea, [role=combobox]")?.focus();
  };
  return (
    <div ref={box} data-setting={id} data-changed={changed.has(id) || undefined} className={cn("relative grid grid-cols-[minmax(0,1fr)] gap-1 **:scroll-mb-24", "data-changed:before:absolute data-changed:before:inset-y-0 data-changed:before:-left-2.5 data-changed:before:w-0.75 data-changed:before:rounded-full data-changed:before:bg-primary")}>
      {children}
      {(now || usual) && (
        <div className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
          {now && <span>{now}</span>}
          {usual && <span>Usually {usual.says}.</span>}
          {usual && <Button type="button" variant="link" size="xs" className="-ml-1 px-1 md:h-6" aria-label={`Use that for ${label}`} onClick={put}>Use that</Button>}
        </div>
      )}
    </div>
  );
}
