import { useLogEntries, useLogged, useLogs, type Budget, type Logged } from "@/api/portal/hooks/logs";
import { BudgetBar } from "@/components/logs/Figures";
import { budgetIn, sayEntries, sayTotals } from "@/components/logs/logWords";
import { Card } from "@/components/ui/card";
import { sayMonthAlone } from "@/lib/values";
import { today } from "../work/workWords";

/** The budget of the project, and what was logged this month, over its work (#3713). Nothing where there is neither. */
export function ProjectFigures({ project }: { project: string }) {
  const any = useLogs().length > 0;
  const to = today();
  const budget = budgetIn(useLogged("project", project, any).data?.logs);
  const month = useLogEntries({ kind: "project", id: project, under: true, from: `${to.slice(0, 7)}-01`, to, limit: 1 }, any).data?.totals ?? [];
  return any && (budget || month.length > 0) && <Figures budget={budget} month={month} name={sayMonthAlone(new Date(`${to}T12:00:00`))} />;
}

const Figures = ({ budget, month, name }: { budget?: Budget; month: Logged[]; name: string }) => (
  <Card role="region" aria-label="Logged" className="flex flex-row flex-wrap items-center gap-x-7 gap-y-3 px-4 py-3">
    {budget && <div className="grid max-w-105 min-w-0 flex-[1_1_16rem] gap-1"><span className="text-muted-foreground">{budget.label} of the project</span><BudgetBar budget={budget} /></div>}
    {month.map((l) => (
      <div key={l.log} className="grid">
        <b className="text-lg leading-snug tabular-nums">{sayTotals(l)}</b>
        <span className="text-xs text-muted-foreground">{month.length > 1 && `${l.label}. `}Logged in {name}{l.totals.length > 0 && `, ${sayEntries(l.count)}`}</span>
      </div>
    ))}
  </Card>
);
