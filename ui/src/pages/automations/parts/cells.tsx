import type { ReactNode } from "react";

import { StatusMark } from "@/components/ui/status";
import type { Tone } from "@/lib/status";
import { cn } from "@/lib/utils";

const LOUD: Partial<Record<Tone, string>> = { bad: "text-destructive", warn: "text-warn" };

/** What a cell says first, and under it why or what else. */
export function TwoLines({ first, second, tone, quiet }: { first: ReactNode; second?: ReactNode; tone?: Tone; /** Dealt with, so it need not stand out. */ quiet?: boolean }) {
  return (
    <span className="grid min-w-0 grid-cols-[minmax(0,1fr)] whitespace-normal">
      <span className={cn("inline-flex min-w-0 items-baseline gap-1.75", tone && !quiet && LOUD[tone])}>
        {tone && <StatusMark tone={tone} />}
        <span className="line-clamp-2 min-w-0 wrap-anywhere">{first}</span>
      </span>
      {second && <span className="line-clamp-2 text-xs wrap-anywhere text-muted-foreground" title={typeof second === "string" ? second : undefined}>{second}</span>}
    </span>
  );
}

export const Quiet = ({ children }: { children: ReactNode }) => <span className="text-muted-foreground">{children}</span>;
