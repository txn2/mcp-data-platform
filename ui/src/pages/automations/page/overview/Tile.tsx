import type { ReactNode } from "react";
import type { LucideIcon } from "lucide-react";

import { StatusMark } from "@/components/ui/status";
import type { Tone } from "@/lib/status";
import { cn } from "@/lib/utils";

interface Props {
  title: string;
  /** The one thing to know. */
  says?: ReactNode;
  tone?: Tone;
  icon?: LucideIcon;
  /** Buttons below the text. */
  buttons?: ReactNode;
  children?: ReactNode;
}

const LOUD: Partial<Record<Tone, string>> = { bad: "text-destructive", warn: "text-warn" };

/** One answer at the top of the page: whether it works, when it runs next, what it made. */
export function Tile({ title, says, tone, icon: Icon, buttons, children }: Props) {
  return (
    <section aria-label={title} className="grid min-w-0 content-start gap-1.5 rounded-lg border bg-card px-3.5 py-3">
      <h2 className="font-medium text-soft-foreground">{title}</h2>
      {says && (
        <p className="flex items-center gap-2 text-base font-semibold">
          {tone ? <StatusMark tone={tone} className="shrink-0" /> : Icon && <Icon aria-hidden className={cn("size-4.5 shrink-0 text-muted-foreground")} />}
          <span className={cn("min-w-0 wrap-anywhere", tone && LOUD[tone])}>{says}</span>
        </p>
      )}
      {children && <div className="grid gap-1 text-muted-foreground wrap-anywhere">{children}</div>}
      {buttons && <div className="mt-1 flex flex-wrap gap-2">{buttons}</div>}
    </section>
  );
}
