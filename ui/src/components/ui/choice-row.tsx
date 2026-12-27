import type { ReactNode } from "react";
import { Check, type LucideIcon } from "lucide-react";

import { cn } from "@/lib/utils";

/** Rows further in than this stand under one another. */
const DEEP = 5;

interface Props {
  name: string;
  detail?: string;
  icon: LucideIcon;
  /** How far in it stands, under the one it is in. */
  depth?: number;
  /** Shows and hides what is in it. */
  fold?: ReactNode;
  /** The rows of one list, of which one is chosen. */
  group: string;
  checked: boolean;
  onPick: () => void;
}

/** One of a list to choose from, the whole width of it to press. Arrow keys go to the next one. */
export function ChoiceRow({ name, detail, icon: Icon, depth = 0, fold, group, checked, onPick }: Props) {
  return (
    <div className={cn("flex min-w-0 items-center border-b has-[input:focus-visible]:outline-2 has-[input:focus-visible]:-outline-offset-2 has-[input:focus-visible]:outline-solid has-[input:focus-visible]:outline-ring", checked ? "bg-selected font-semibold" : "hover:bg-accent")} style={{ paddingLeft: `${0.375 + Math.min(depth, DEEP) * 1.125}rem` }}>
      {fold ?? <span aria-hidden className="w-1.5 shrink-0" />}
      <label className="relative flex min-h-9 min-w-0 flex-1 cursor-pointer items-center gap-2 py-1.5 pr-3 max-md:min-h-11">
        <input type="radio" name={group} checked={checked} onChange={onPick} className="sr-only" />
        <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
        <span className="min-w-0 flex-1 wrap-anywhere">{name}{detail && <span className="block text-xs font-normal text-muted-foreground">{detail}</span>}</span>
        {checked && <Check aria-hidden className="size-4 shrink-0 text-link" />}
      </label>
    </div>
  );
}
