import { CircleX, LoaderCircle } from "lucide-react";

import type { FlowStep } from "@/api/automations/flow";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import type { Mark } from "./runOnSteps";
import type { Shown } from "./shown";
import { DOES, doesOf, wordsOf } from "./stepWords";

const LOUD: Record<Mark["state"], string> = { ok: "text-foreground", bad: "text-destructive font-medium", now: "text-link font-medium", off: "text-muted-foreground" };

export function MarkText({ mark }: { mark: Mark | null }) {
  if (!mark) return null;
  return (
    <span className={cn("flex items-center gap-1 text-xs [&_svg]:size-3.5", LOUD[mark.state])}>
      {mark.state === "bad" && <CircleX aria-hidden />}
      {mark.state === "now" && <LoaderCircle aria-hidden className="motion-safe:animate-spin" />}
      {mark.text}
    </span>
  );
}

const ROW = "h-auto w-full items-start justify-start gap-2.5 border-l-4 px-3 py-2 text-left font-normal whitespace-normal max-md:min-h-11";

/** One step: its number, what it does and where, and how it went. Pressing it opens what is known about it. */
export function StepRow({ step, no, shown, short = false }: { step: FlowStep; no: number; shown: Shown; /** Without what the author wrote about it. */ short?: boolean }) {
  const { name, on } = wordsOf(step, shown.names);
  const { icon: Icon, edge, text } = DOES[doesOf(step)];
  const mark = shown.mark(step);
  const chosen = shown.chosen === step.id;
  return (
    <Button type="button" variant="outline" id={`step-${step.id}`} aria-pressed={chosen} onClick={() => shown.onChoose(step.id)} className={cn(ROW, "border-border", edge, chosen && "bg-selected", mark?.state === "bad" && "border-destructive bg-error-surface", mark?.state === "off" && "border-dashed")}>
      <span className="min-w-4 text-muted-foreground tabular-nums">{sayCount(no)}</span>
      <Icon aria-hidden className={cn("mt-0.5", text)} />
      <span className="grid min-w-0 flex-1 gap-0.5">
        <b className="font-semibold wrap-anywhere">{name}</b>
        {on && <span className="text-xs text-muted-foreground wrap-anywhere">{on}</span>}
        {step.purpose && !short && <span className="line-clamp-2 text-xs text-muted-foreground wrap-anywhere">{step.purpose}</span>}
        <MarkText mark={mark} />
      </span>
    </Button>
  );
}
