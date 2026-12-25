import * as React from "react";
import { Lock } from "lucide-react";

import { cn } from "@/lib/utils";
import { Button } from "./button";
import { SectionContext } from "./settings-section";

/** Settings that belong together, in a box of their own. Short ones stand side by side where there is room. */
export function SettingsGroup({ title, about, children }: { title?: string; about?: React.ReactNode; children: React.ReactNode }) {
  const named = React.useId();
  return (
    <div role="group" aria-labelledby={title && named} className="@container grid grid-cols-[minmax(0,1fr)] content-start gap-3.5 rounded-lg border bg-card p-3 md:p-4">
      {title && (
        <div className="grid gap-0.5">
          <h2 id={named} className="text-base font-semibold">{title}</h2>
          {about && <p className="text-muted-foreground">{about}</p>}
        </div>
      )}
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-x-7 gap-y-5 @xl:grid-cols-2 @4xl:grid-cols-3">{children}</div>
    </div>
  );
}

interface SettingProps {
  /** The one it has in the list of what changed, and in the search. */
  id: string;
  label: string;
  /** The value in words, for when it cannot be changed: "On", "Stored", "Nobody". */
  says: string;
  /** How things are today, beside the choice: "7 wait now." */
  now?: string;
  /** The value most have, or the one in the configuration file. Left out while this is it. */
  usual?: { says: string; inFile?: boolean; onUse: () => void };
  /** The configuration file sets it, so it cannot be changed here. */
  fromFile?: boolean;
  /** The configuration file sets it as long as nothing is saved here. */
  inFile?: boolean;
  /** It needs the width of its box: a choice with explanations, a list, long text. */
  wide?: boolean;
  children: React.ReactNode;
}

/**
 * One setting: its field, how things are now, and the way back to the usual
 * value. Where nobody can change it here, its value is text, since a field
 * that does nothing looks broken.
 */
export function Setting(props: SettingProps) {
  const { still } = React.useContext(SectionContext);
  return still || props.fromFile ? <Fixed {...props} /> : <Editable {...props} />;
}

function Fixed({ id, label, says, fromFile, wide }: SettingProps) {
  return (
    <div data-setting={id} tabIndex={-1} className={cn("grid gap-0.5 outline-none", wide && "col-span-full")}>
      <span className="font-semibold">{label}</span>
      <span className="wrap-anywhere whitespace-pre-line">{says}</span>
      {fromFile && <span className="text-xs text-muted-foreground"><Lock aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />Set in the configuration file. Only someone who installs this platform can change it.</span>}
    </div>
  );
}

const CHANGED = "data-changed:before:absolute data-changed:before:inset-y-0 data-changed:before:-left-2.5 data-changed:before:w-0.75 data-changed:before:rounded-full data-changed:before:bg-primary";

function Editable({ id, label, now, usual, inFile, wide, children }: SettingProps) {
  const { changed } = React.useContext(SectionContext);
  const box = React.useRef<HTMLDivElement>(null);
  const put = () => {
    usual?.onUse();
    // The button goes away once the value is the usual one.
    box.current?.querySelector<HTMLElement>("input, textarea, [role=combobox], [role=switch]")?.focus();
  };
  const says = [now, inFile && "It comes from the configuration file, until another value is saved here."].filter(Boolean);
  return (
    <div ref={box} data-setting={id} data-changed={changed.has(id) || undefined} className={cn("relative grid grid-cols-[minmax(0,1fr)] gap-1 **:scroll-mb-24", wide && "col-span-full", CHANGED)}>
      {children}
      {(says.length > 0 || usual) && (
        <div className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
          {says.map((s) => <span key={String(s)}>{s}</span>)}
          {usual && (
            <span>
              {usual.inFile ? "The configuration file says" : "Usually"} {usual.says}.
              <Button type="button" variant="link" size="xs" className="ml-1 px-1 md:h-6" aria-label={`Use that for ${label}`} onClick={put}>Use that</Button>
            </span>
          )}
        </div>
      )}
    </div>
  );
}
