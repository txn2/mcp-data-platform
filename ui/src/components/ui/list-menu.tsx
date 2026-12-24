import * as React from "react";
import { ChevronDown } from "lucide-react";

import type { Action, Choice } from "./action-menu";
import { Button } from "./button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "./dropdown-menu";

function Item({ action: { icon: Icon, label, hint, reason, onSelect }, destructive }: { action: Action; destructive?: boolean }) {
  const under = reason ?? hint;
  return (
    <DropdownMenuItem variant={destructive ? "destructive" : "default"} aria-disabled={reason ? true : undefined} onSelect={(e) => (reason ? e.preventDefault() : onSelect())}>
      {Icon && <Icon aria-hidden />}
      <span className="min-w-0 flex-1 wrap-anywhere">
        <span className="block font-medium">{label}</span>
        {under && <span className="block text-xs text-muted-foreground">{under}</span>}
      </span>
    </DropdownMenuItem>
  );
}

/** A menu behind a button with words, for what is done with a whole list. */
export function ListMenu({ ref, label, strong = false, choices, groups = [], destructive = [] }: {
  ref?: React.Ref<HTMLButtonElement>;
  label: string;
  /** The one thing to do next. */
  strong?: boolean;
  /** Choices of which one is chosen, in sections. */
  choices?: { value: string; onChange: (value: string) => void; sections: { label?: string; options: Choice[] }[] };
  groups?: Action[][];
  destructive?: Action[];
}) {
  const filled = [...groups.filter((g) => g.length > 0).map((g) => ({ list: g, red: false })), ...(destructive.length ? [{ list: destructive, red: true }] : [])];
  if (!choices && filled.length === 0) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button ref={ref} type="button" variant={strong ? "default" : "outline"}>{label}<ChevronDown aria-hidden /></Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-68">
        {choices && (
          <DropdownMenuRadioGroup value={choices.value} onValueChange={choices.onChange}>
            {choices.sections.filter((s) => s.options.length > 0).map((s, i) => (
              <React.Fragment key={s.label ?? i}>
                {i > 0 && <DropdownMenuSeparator />}
                {s.label && <DropdownMenuLabel className="text-xs font-semibold text-muted-foreground">{s.label}</DropdownMenuLabel>}
                {s.options.map((o) => <DropdownMenuRadioItem key={o.value} value={o.value}><span className="min-w-0 flex-1 wrap-anywhere">{o.label}</span></DropdownMenuRadioItem>)}
              </React.Fragment>
            ))}
          </DropdownMenuRadioGroup>
        )}
        {filled.map(({ list, red }, i) => (
          <React.Fragment key={i}>
            {(choices || i > 0) && <DropdownMenuSeparator />}
            {list.map((a) => <Item key={a.id} action={a} destructive={red} />)}
          </React.Fragment>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
