import { CircleCheck, CircleX, Clock, TriangleAlert, type LucideIcon } from "lucide-react";

import type { DomainState } from "@/api/sites/domains";
import { cn } from "@/lib/utils";
import { sayDomain, type Tone } from "./domainWords";

const LOOKS: Record<Tone, [LucideIcon, string]> = { ok: [CircleCheck, "text-ok"], warn: [TriangleAlert, "text-warn"], error: [CircleX, "text-destructive"], plain: [Clock, "text-muted-foreground"] };

/** How a domain stands: in one line of a list, or in a sentence. */
export function DomainStatus({ state, short = false }: { state: DomainState; short?: boolean }) {
  const said = sayDomain(state);
  const [Icon, look] = LOOKS[said.tone];
  return (
    <span className={cn("inline-flex min-w-0 max-w-full gap-1.25", short ? "items-center align-middle" : "items-start")}>
      <Icon aria-hidden className={cn("size-3.5 shrink-0", look, !short && "mt-0.75")} />
      <span className={cn("min-w-0", short && "truncate")}>{short ? said.short : said.text}</span>
    </span>
  );
}
