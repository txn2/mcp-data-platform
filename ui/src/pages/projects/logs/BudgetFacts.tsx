import { useLogged, useLogs, type Budget, type LogTarget } from "@/api/portal/hooks/logs";
import { BudgetBar } from "@/components/logs/Figures";
import { budgetIn } from "@/components/logs/logWords";
import { Fact } from "../work/item/ThingHead";

const GIVEN = "of this is given to its work items";

const sayGiven = (b?: Budget) => b?.given_out && `${b.given_out.text} ${GIVEN}`;

/** How much of its budget an epic or a work item has used, or how much of the epic's a work item without one has (#3713). */
export function BudgetFacts({ kind, id }: { kind: LogTarget; id: string }) {
  const { data } = useLogged(kind, id, useLogs().length > 0);
  const own = budgetIn(data?.logs);
  const shown = own ?? data?.above;
  if (!shown) return null;
  return <Fact label={own ? `${shown.label} used` : `${shown.label} of the epic`} sub={sayGiven(own)}><BudgetBar budget={shown} /></Fact>;
}
