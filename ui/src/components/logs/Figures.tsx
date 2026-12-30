import type { Budget, Logged } from "@/api/portal/hooks/logs";
import { cn } from "@/lib/utils";
import { budgetIn, isOver, sayRest, sayTotals } from "./logWords";

// What is recorded, beside its budget where there is one (#3713).

/** The part of a whole. More than the whole fills it, in red, and is also said in words. */
export function ShareBar({ percent, label, over = false }: { percent: number; label: string; over?: boolean }) {
  return (
    <span role="img" aria-label={label} className="block h-2 overflow-hidden rounded-full bg-muted">
      <span className={cn("block h-full", over ? "bg-destructive" : "bg-primary")} style={{ width: `${Math.max(0, Math.min(100, percent))}%` }} />
    </span>
  );
}

/** "5h 15m of 130h · 124h 45m left", under its bar. */
export function BudgetBar({ budget: b, className }: { budget: Budget; className?: string }) {
  const over = isOver(b);
  return (
    <span data-slot="budget" className={cn("grid min-w-0 gap-1", className)}>
      <ShareBar percent={b.percent} over={over} label={`${b.label}: ${b.percent} percent used`} />
      <span className={cn("text-xs text-muted-foreground tabular-nums", over && "text-destructive")}>
        <b className={over ? "" : "text-foreground"}>{b.used.text}</b> of {b.budget.text} · <b className={over ? "" : "text-foreground"}>{sayRest(b)}</b>
      </span>
    </span>
  );
}

/** The cell of a list: the budget, or what is recorded without one. Nothing where there is neither. */
export function LoggedFigure({ logged = [], className }: { logged?: Logged[]; className?: string }) {
  const budget = budgetIn(logged);
  const others = logged.filter((l) => l.count > 0 && !l.budget);
  if (!budget && others.length === 0) return null;
  return (
    <span className={cn("grid min-w-0 gap-1", className)}>
      {budget && <BudgetBar budget={budget} />}
      {others.map((l) => <span key={l.log} title={l.label} className="tabular-nums wrap-anywhere">{(budget || others.length > 1) && <span className="text-xs text-muted-foreground">{l.label} </span>}{sayTotals(l)}</span>)}
    </span>
  );
}
