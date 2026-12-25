import type { ReactNode } from "react";
import { ChevronDown, ChevronRight, CornerDownLeft, OctagonX, Repeat, SkipForward } from "lucide-react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { MarkText } from "./StepRow";
import type { Shown } from "./shown";
import { stepsIn, type Item } from "./tree";

// The places between the steps, which look the same in the list and in the drawing.

export const LineLink = ({ line, shown }: { line: number; shown: Shown }) => (line > 0 ? <Button type="button" variant="link" className="px-0" onClick={() => shown.onLine(line)}>Line {sayCount(line)}</Button> : null);

const Off = ({ shown }: { shown: Shown }) => <MarkText mark={{ state: "off", text: shown.notReached }} />;

type End = Extract<Item, { kind: "stop" | "return" }>;

/** Where a run ends before the last step. */
export function EndPlace({ item, shown }: { item: End; shown: Shown }) {
  const here = shown.failed(item.id);
  const stop = item.kind === "stop";
  const Icon = stop ? OctagonX : CornerDownLeft;
  const words = here ? "The run failed here" : stop ? "The run fails here" : "The run ends here";
  return (
    <div className={cn("flex w-full items-start gap-2.5 rounded-md border border-dashed bg-card px-3 py-2", here && "border-solid border-destructive bg-error-surface")}>
      <Icon aria-hidden className={cn("mt-0.5 size-4 shrink-0", here ? "text-destructive" : "text-muted-foreground")} />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <b className="font-semibold">{words}</b>
        {item.text && <span className="text-xs text-muted-foreground wrap-anywhere">“{item.text}”</span>}
        {shown.missed(item) && <Off shown={shown} />}
      </div>
      <LineLink line={item.line} shown={shown} />
    </div>
  );
}

export const LeavePlace = () => (
  <div className="flex w-full items-center gap-2.5 rounded-md border border-dashed bg-card px-3 py-2"><SkipForward aria-hidden className="size-4 shrink-0 text-muted-foreground" />The steps below are left out</div>
);

type Around = Extract<Item, { kind: "loop" | "function" }>;

/** The heading of what is repeated, or of a function, which can be closed. */
export function AroundHead({ item, shown }: { item: Around; shown: Shown }) {
  const missed = shown.missed(item);
  if (item.kind === "loop") {
    return (
      <div className="flex items-start gap-2.5">
        <Repeat aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
        <div className="grid min-w-0 gap-0.5"><b className="font-semibold">Repeated</b><code className="font-mono text-code text-muted-foreground wrap-anywhere">{item.text}</code>{missed && <Off shown={shown} />}</div>
      </div>
    );
  }
  const closed = shown.closed.has(item.id);
  return (
    <Button type="button" variant="ghost" aria-expanded={!closed} onClick={() => shown.onFold(item.id)} className="h-auto min-h-control w-full items-start justify-start px-1 py-1 text-left font-normal whitespace-normal">
      {closed ? <ChevronRight aria-hidden className="mt-0.5" /> : <ChevronDown aria-hidden className="mt-0.5" />}
      <span className="grid min-w-0 gap-0.5">
        <b className="font-semibold wrap-anywhere">{item.caption || item.text}</b>
        <span className="text-xs text-muted-foreground wrap-anywhere">Function <code className="font-mono text-code">{item.text}</code>, {plural(stepsIn(item.items).length, "step")}</span>
        {shown.failed(item.id) ? <MarkText mark={{ state: "bad", text: "The run failed in this function" }} /> : missed && <Off shown={shown} />}
      </span>
    </Button>
  );
}

export const StartHead = ({ text }: { text: string }) => <h4 className="font-semibold wrap-anywhere">When it is started with <code className="font-mono text-code">{text}</code></h4>;

/** A group of steps with its own border. */
export const Group = ({ children }: { children: ReactNode }) => <div className="grid gap-2 rounded-md border bg-background p-2.5">{children}</div>;
