import { useState } from "react";
import { ChevronRight } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Card, CardAction, CardContent, CardHeader } from "@/components/ui/card";
import { cn } from "@/lib/utils";

/**
 * One part of a page: its title, what can be done with that part, and what it
 * holds. It may also fold (#1407): then a line beside the title still says
 * what is in it, so folding hides the controls and never the fact.
 */
export function SectionCard({
  title,
  action,
  className,
  children,
  collapsible = false,
  defaultOpen = true,
  summary,
  ...props
  // `title` is the section's heading, not the box's tooltip.
}: Omit<React.ComponentProps<typeof Card>, "title"> & {
  title: React.ReactNode;
  /** What can be done with this part. */
  action?: React.ReactNode;
  collapsible?: boolean;
  /** How a part that folds starts. */
  defaultOpen?: boolean;
  /** Said beside the title while it is folded. */
  summary?: React.ReactNode;
}) {
  const [open, setOpen] = useState(defaultOpen);
  const heading = "text-base font-semibold";
  return (
    <Card className={cn("gap-3", className)} {...props}>
      <CardHeader className="grid-rows-1 gap-y-0 max-md:gap-y-2">
        {collapsible ? (
          <Button type="button" variant="ghost" wrap aria-expanded={open} onClick={() => setOpen(!open)} className="-my-1 -ml-2 justify-start justify-self-start px-2">
            <ChevronRight aria-hidden className={cn("size-4 text-muted-foreground", open && "rotate-90")} />
            <h2 className={cn(heading, "shrink-0")}>{title}</h2>
            {!open && summary && <span className="truncate font-normal text-muted-foreground">{summary}</span>}
          </Button>
        ) : (
          <h2 className={heading}>{title}</h2>
        )}
        {action && <CardAction className="row-span-1 self-center">{action}</CardAction>}
      </CardHeader>
      {(!collapsible || open) && <CardContent>{children}</CardContent>}
    </Card>
  );
}
