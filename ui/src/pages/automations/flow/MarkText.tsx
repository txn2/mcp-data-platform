import { CircleCheck, CircleSlash, CircleX, LoaderCircle, type LucideIcon } from "lucide-react";

import { cn } from "@/lib/utils";
import type { Mark } from "./runOnSteps";

const LOOKS: Record<Mark["state"], { icon: LucideIcon; look: string }> = {
  ok: { icon: CircleCheck, look: "text-muted-foreground" },
  bad: { icon: CircleX, look: "font-medium text-destructive" },
  now: { icon: LoaderCircle, look: "font-medium text-link [&_svg]:motion-safe:animate-spin" },
  off: { icon: CircleSlash, look: "text-muted-foreground" },
};

/** What a run did at a step. */
export function MarkText({ mark }: { mark: Mark | undefined }) {
  if (!mark) return null;
  const { icon: Icon, look } = LOOKS[mark.state];
  return <span className={cn("flex items-start gap-1.25 text-xs", look)}><Icon aria-hidden className="mt-0.5 size-3.25 shrink-0" />{mark.text}</span>;
}
