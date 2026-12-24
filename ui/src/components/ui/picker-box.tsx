import * as React from "react";
import { ChevronDown, Search, TriangleAlert, X } from "lucide-react";

import { useIsMobile } from "@/hooks/useIsMobile";
import type { PickItem } from "@/lib/picker";
import type { PickerState } from "@/lib/pickerState";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { boxClass, type ControlProps } from "./field";
import { ItemPicture } from "./picker-item";
import { PickerList } from "./picker-list";

export interface PickerBoxProps {
  picker: PickerState;
  /** From the field around it. */
  control: ControlProps;
  /** The element that names it, or nothing: then the label is read out. */
  labelledBy?: string;
  required?: boolean;
  /** What it says with nothing chosen: what that means, such as "Every connection". */
  empty?: string;
}

/** The box itself: what is chosen, where to type, and the list under it. On a phone the open one takes the whole screen. */
export function PickerBox({ picker, control, labelledBy, required, empty }: PickerBoxProps) {
  const phone = useIsMobile();
  const list = React.useId();
  const { open, chosen, many } = picker;
  const full = open && phone;
  const button = !many && chosen[0] && !open && !picker.problem;
  return (
    <div
      ref={picker.box}
      data-slot="picker"
      className={cn("min-w-0", full && "fixed inset-0 z-60 flex flex-col bg-card pt-[env(safe-area-inset-top)]")}
      onBlur={picker.leave}
    >
      {full && <div className="px-4 pt-3 pb-2 text-base font-semibold wrap-anywhere">{picker.label}</div>}
      {button
        ? <Chosen picker={picker} item={chosen[0]!} control={control} labelledBy={labelledBy} required={required} />
        : <Typing picker={picker} control={control} labelledBy={labelledBy} empty={empty} phone={phone} list={list} />}
      {open && <PickerList picker={picker} id={list} phone={phone} />}
    </div>
  );
}

/** One chosen value, which a press opens the list on. */
function Chosen({ picker, item, control, labelledBy, required }: Omit<PickerBoxProps, "empty"> & { item: PickItem }) {
  const { disabled, "aria-required": _, ...rest } = control;
  const name = labelledBy ? { "aria-labelledby": `${labelledBy} ${control.id}-value` } : { "aria-label": `${picker.label}: ${item.name}` };
  const open = (first?: number) => { picker.start(first); picker.toMain(); };
  return (
    <div className="flex gap-1.5">
      <div className="relative min-w-0 flex-1">
        <button
          {...rest}
          {...name}
          type="button"
          data-pick="main"
          disabled={disabled}
          aria-haspopup="listbox"
          className={cn(boxClass, "block cursor-pointer truncate px-9 text-left")}
          onClick={() => open()}
          onKeyDown={(e) => {
            if (e.key !== "ArrowDown") return;
            e.preventDefault();
            open(0);
          }}
        >
          <bdi id={`${control.id}-value`}>{item.name}</bdi>
        </button>
        {/* Over the button, not in it: a picture's letters are no part of its name. */}
        <span aria-hidden className={cn("pointer-events-none absolute inset-y-0 right-2.5 left-2.5 flex items-center justify-between", disabled && "text-muted-foreground")}>
          <Sign item={item} />
          <ChevronDown className="size-4 text-muted-foreground" />
        </span>
      </div>
      {!required && !disabled && <IconButton label={`Remove ${item.name}`} className="self-center" onClick={() => picker.remove(item.id)}><X /></IconButton>}
    </div>
  );
}

/** Its picture, or a warning when it no longer works. */
function Sign({ item }: { item: PickItem }) {
  return item.trouble && !item.minor ? <TriangleAlert className="size-3.5 shrink-0 text-warn" aria-hidden /> : <ItemPicture item={item} small />;
}

type TypingProps = Omit<PickerBoxProps, "required"> & { phone: boolean; list: string };

const FRAME = "flex min-h-field w-full min-w-0 cursor-text flex-wrap items-center gap-1.5 rounded-md border border-input bg-card px-1.5 py-1 max-md:py-0.5 focus-within:outline-2 focus-within:outline-solid focus-within:outline-offset-1 focus-within:outline-ring has-aria-invalid:border-destructive has-disabled:border-dashed has-disabled:bg-background";

function Typing({ picker, control, labelledBy, empty, phone, list }: TypingProps) {
  const { open, chosen, many } = picker;
  const box = React.useRef<HTMLDivElement>(null);
  // A press beside the text is a press on the box.
  const beside = (e: React.MouseEvent) => {
    if (e.target !== e.currentTarget) return;
    e.preventDefault();
    box.current?.querySelector("input")?.focus();
    if (!open) picker.start();
  };
  return (
    <div ref={box} className={cn(FRAME, phone && open && "mx-3 max-h-38 w-auto shrink-0 overflow-y-auto")} onMouseDown={beside}>
      {many && chosen.length > 0 ? <Chips picker={picker} phone={phone} disabled={control.disabled} /> : <Search className="ml-1 size-4 shrink-0 text-muted-foreground" aria-hidden />}
      <Input picker={picker} control={control} labelledBy={labelledBy} empty={empty} list={list} />
      <End picker={picker} phone={phone} />
    </div>
  );
}

/** What the empty box says: what no choice means at rest, and what to type once it is open. */
function sayInBox({ open, chosen, many, source }: PickerState, empty?: string): string {
  if (chosen.length > 0 && many) return "Add another";
  return open || !empty ? source.placeholder : empty;
}

function Input({ picker, control, labelledBy, empty, list }: Omit<TypingProps, "phone">) {
  const { open, at } = picker;
  const { "aria-required": _, ...rest } = control;
  const lines = open && picker.sections.length > 0;
  return (
    <input
      {...rest}
      data-pick="main"
      role="combobox"
      aria-autocomplete="list"
      aria-expanded={open}
      aria-controls={lines ? list : undefined}
      aria-activedescendant={lines && at >= 0 ? `${list}-${at}` : undefined}
      aria-label={labelledBy ? undefined : picker.label}
      aria-labelledby={labelledBy}
      placeholder={sayInBox(picker, empty)}
      value={picker.text}
      autoComplete="off"
      spellCheck={false}
      className="h-7 min-w-20 flex-1 bg-transparent text-ellipsis px-1 text-field outline-none placeholder:text-muted-foreground disabled:text-muted-foreground max-md:h-11"
      onChange={(e) => picker.type(e.target.value)}
      onFocus={picker.arrive}
      onClick={() => { if (!open) picker.start(); }}
      onKeyDown={picker.byKey}
      onPaste={picker.paste}
    />
  );
}

function End({ picker, phone }: { picker: PickerState; phone: boolean }) {
  if (!picker.open && picker.text === "") return null;
  const [say, press] = picker.open ? [phone ? "Done" : "Close", picker.close] : ["Clear", picker.clear];
  return <Button type="button" variant="link" size="xs" className="no-underline hover:underline" onClick={press}>{say}</Button>;
}

/** How many chosen ones stand in the box before the rest fold into one button. */
function shownChips(count: number, { open, phone, wide }: { open: boolean; phone: boolean; wide: boolean }): number {
  if (open) return count > (phone ? 4 : 40) ? 0 : count;
  const room = phone ? 4 : 8;
  return count > room && !wide ? room - 2 : count;
}

function Chips({ picker, phone, disabled }: { picker: PickerState; phone: boolean; disabled?: boolean }) {
  const { chosen, open } = picker;
  const [wide, setWide] = React.useState(false);
  const n = shownChips(chosen.length, { open, phone, wide });
  const folds = !open && wide && chosen.length > (phone ? 4 : 8);
  return (
    <>
      {chosen.slice(0, n).map((item) => <Chip key={item.id} item={item} disabled={disabled} onRemove={() => picker.remove(item.id)} />)}
      {n < chosen.length && (
        <Button type="button" variant="link" size="xs" disabled={disabled} className="no-underline hover:underline" onClick={() => (open ? picker.browse(true) : setWide(true))}>
          {open ? `${chosen.length} selected` : `${chosen.length - n} more`}
        </Button>
      )}
      {folds && <Button type="button" variant="link" size="xs" className="no-underline hover:underline" onClick={() => setWide(false)}>Show fewer</Button>}
    </>
  );
}

function Chip({ item, disabled, onRemove }: { item: PickItem; disabled?: boolean; onRemove: () => void }) {
  const bad = Boolean(item.trouble) && !item.minor;
  return (
    <span data-slot="picker-chip" className={cn("inline-flex max-w-full min-w-0 items-center gap-1.5 rounded-sm bg-muted pl-1.5 md:h-6.5", disabled && "pr-1.5", bad && "bg-error-surface")}>
      <Sign item={item} />
      <span className="max-w-60 min-w-0 truncate" title={item.name}><bdi>{item.name}</bdi></span>
      {item.fresh && <span className="min-w-0 shrink-[9] truncate text-xs text-muted-foreground">· {item.fresh}</span>}
      {!disabled && (
        <button type="button" data-pick-chip={item.id} aria-label={`Remove ${item.name}`} className="grid size-control shrink-0 cursor-pointer place-items-center rounded-sm outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-1 focus-visible:outline-ring md:size-6.5" onClick={onRemove}>
          <X className="size-3.5" aria-hidden />
        </button>
      )}
    </span>
  );
}
