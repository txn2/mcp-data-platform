import { useId, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { sayCount } from "@/lib/values";

/** One box of what is known of a thing, with its name and at most one button for it. */
export function FactCard({ title, count, action, children }: { title: string; count?: number; action?: ReactNode; children: ReactNode }) {
  const id = useId();
  return (
    <Card role="group" aria-labelledby={id} className="grid grid-cols-[minmax(0,1fr)] gap-2 px-3.5 py-2.5">
      <div className="flex min-h-control items-center gap-2">
        <h2 id={id} className="min-w-0 flex-1 font-semibold">{title}{Boolean(count) && <span className="ml-1.5 font-normal text-muted-foreground">{sayCount(count!)}</span>}</h2>
        {action}
      </div>
      {children}
    </Card>
  );
}

/** The small button of a box. `about` says after its words what it changes, to a screen reader. */
export const CardAct = ({ children, about, onClick }: { children: string; about?: string; onClick: () => void }) => (
  <Button type="button" variant="link" className="shrink-0 px-1" onClick={onClick}>{children}{about && <span className="sr-only"> {about}</span>}</Button>
);

/** Facts in two columns: what, and how it is. */
export function FactRows({ children }: { children: ReactNode }) {
  return <dl className="grid grid-cols-[7rem_minmax(0,1fr)] items-baseline gap-x-3 gap-y-1.5">{children}</dl>;
}

export function FactRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 wrap-anywhere">{children}</dd>
    </>
  );
}
