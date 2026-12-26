import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Button, type ButtonProps } from "@/components/ui/button";
import type { Action } from "@/components/ui/action-menu";
import { Fragment } from "react";

/** A menu that opens from its own words, such as "You are a Lead". */
export function TextMenu({ text, heading, groups, label, variant = "link", className = "-ml-1 min-w-0 px-1 font-normal no-underline hover:underline md:h-6.5" }: {
  text: React.ReactNode;
  heading?: React.ReactNode;
  groups: Action[][];
  label?: string;
  variant?: ButtonProps["variant"];
  className?: string;
}) {
  const filled = groups.filter((g) => g.length > 0);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant={variant} className={className} aria-label={label}>{text}</Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-76">
        {heading && <DropdownMenuLabel className="border-b pb-2 font-normal whitespace-normal">{heading}</DropdownMenuLabel>}
        {filled.map((g, i) => (
          <Fragment key={i}>
            {i > 0 && <DropdownMenuSeparator />}
            {g.map(({ id, label: said, icon: Icon, hint, reason, onSelect }) => (
              <DropdownMenuItem key={id} aria-disabled={reason ? true : undefined} onSelect={(e) => (reason ? e.preventDefault() : onSelect())}>
                {Icon && <Icon aria-hidden />}
                <span className="min-w-0 flex-1 break-words"><span className="block font-medium">{said}</span>{(reason ?? hint) && <span className="block text-xs text-muted-foreground">{reason ?? hint}</span>}</span>
              </DropdownMenuItem>
            ))}
          </Fragment>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
