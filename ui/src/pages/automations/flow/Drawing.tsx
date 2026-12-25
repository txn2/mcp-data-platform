import type { ReactNode } from "react";

import { cn } from "@/lib/utils";
import { AroundHead, EndPlace, LeavePlace, LineLink, StartHead } from "./places";
import type { Shown } from "./shown";
import { StepRow } from "./StepRow";
import type { Item } from "./tree";

type Decides = Extract<Item, { kind: "if" }>;

/** The way from one box to the next. */
const Way = ({ arrow = true, grows = false }: { arrow?: boolean; grows?: boolean }) => (
  <span aria-hidden className={cn("relative mx-auto block w-0.5 bg-foreground/60", grows ? "min-h-4 flex-1" : "h-5")}>
    {arrow && <span className="absolute -bottom-px left-1/2 size-0 -translate-x-1/2 border-x-4 border-t-6 border-x-transparent border-t-foreground/60" />}
  </span>
);

const Box = ({ children, className }: { children: ReactNode; className?: string }) => <div className={cn("mx-auto w-72 max-w-full", className)}>{children}</div>;

/** Whether the run goes on after the last of these. */
const goesOn = (items: Item[]) => !["stop", "return", "leave"].includes(items[items.length - 1]?.kind ?? "");

const ROUND = "mx-auto w-fit rounded-full border border-input bg-card px-3 py-1 text-xs font-semibold";

/** One answer, with its part of the lines that join the two above and below. */
function Answer({ items, shown, word, side }: { items: Item[]; shown: Shown; word: string; side: "left" | "right" }) {
  const on = goesOn(items);
  const half = side === "left" ? "left-1/2 right-0" : "left-0 right-1/2";
  return (
    <div className="relative flex min-w-40 flex-col">
      <span aria-hidden className={cn("absolute top-0 h-0.5 bg-foreground/60", half)} />
      <Way arrow={false} />
      <span className={ROUND}>{word}</span>
      {items.length > 0 && <><Way /><div className="px-2"><Boxes items={items} shown={shown} /></div></>}
      {on ? <Way arrow={false} grows /> : <span className="flex-1" />}
      {on && <span aria-hidden className={cn("absolute bottom-0 h-0.5 bg-foreground/60", half)} />}
    </div>
  );
}

function Question({ item, shown }: { item: Decides; shown: Shown }) {
  return (
    <>
      <div className="mx-auto grid w-fit max-w-96 justify-items-center gap-1 rounded-lg border border-foreground/60 bg-card px-4 py-2 text-center">
        <span className="text-xs text-muted-foreground">Is this true?</span>
        <code className="font-mono text-code wrap-anywhere">{item.text}</code>
        {item.text.endsWith("…") && <LineLink line={item.line} shown={shown} />}
      </div>
      <Way arrow={false} />
      <div className="mx-auto grid w-fit min-w-full grid-cols-2 md:min-w-0">
        <Answer items={item.yes} shown={shown} word="Yes" side="left" />
        <Answer items={item.no} shown={shown} word="No" side="right" />
      </div>
    </>
  );
}

function One({ item, shown }: { item: Item; shown: Shown }) {
  switch (item.kind) {
    case "step": return <Box><StepRow step={item.step} no={item.no} shown={shown} short /></Box>;
    case "if": return <Question item={item} shown={shown} />;
    case "leave": return <Box><LeavePlace /></Box>;
    case "start": return <div className="grid gap-2 pb-6"><div className="text-center"><StartHead text={item.text} /></div><Way /><Boxes items={item.items} shown={shown} /></div>;
    case "loop":
    case "function": {
      const closed = shown.closed.has(item.id);
      return (
        <div className={cn("mx-auto grid w-fit max-w-full min-w-80 gap-3 rounded-md border bg-card/60 p-3", item.kind === "loop" && "border-dashed")}>
          <AroundHead item={item} shown={shown} />
          {!closed && <div><Boxes items={item.items} shown={shown} /></div>}
        </div>
      );
    }
    default: return <Box><EndPlace item={item} shown={shown} /></Box>;
  }
}

function Boxes({ items, shown }: { items: Item[]; shown: Shown }) {
  return items.map((item, i) => (
    <div key={item.id}>
      {i > 0 && items[i - 1]!.kind !== "start" && <Way />}
      <One item={item} shown={shown} />
    </div>
  ));
}

/** The same steps as a drawing. The list has every word of it, so this is for those who see it. */
export function Drawing({ items, shown, start, end, zoom }: { items: Item[]; shown: Shown; start: string; /** What is said at the end of a run that did not come there. */ end?: string; zoom: number }) {
  const several = items.some((i) => i.kind === "start");
  return (
    <div role="group" aria-label="Drawing of the steps" tabIndex={0} className="overflow-auto rounded-md border bg-background p-4 outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">
      <div className="mx-auto w-fit min-w-full" style={{ zoom }}>
        <div className={ROUND}>{start}</div>
        {!several && <Way />}
        <Boxes items={items} shown={shown} />
        {!several && goesOn(items) && <Way />}
        {!several && <div className={cn(ROUND, end && "border-dashed")}>End{end && <span className="font-normal text-muted-foreground">, {end.toLowerCase()}</span>}</div>}
      </div>
    </div>
  );
}
