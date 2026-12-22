import type { ScriptRun } from "@/api/portal/hooks/scripts";
import { Badge } from "@/components/ui/badge";
import { TableCell } from "@/components/ui/table";

// The environment each run executed in (#3255): one event's runs in dev and
// in prod read as one in each. A script no application holds has none, and
// its run table has no such column.

/** hasEnvironments reports whether any run of a listing names its environment. */
export function hasEnvironments(runs: ScriptRun[]): boolean {
  return runs.some((r) => !!r.environment);
}

/** runColumns is the run table's width: base, one less on a phone, one more with environments. */
export function runColumns(base: number, phone: boolean, withEnvironment: boolean): number {
  return base - (phone ? 1 : 0) + (withEnvironment ? 1 : 0);
}

/** RunEnvironmentCell names the environment a run executed in. */
export function RunEnvironmentCell({ run }: { run: ScriptRun }) {
  return (
    <TableCell>
      {run.environment && (
        <Badge variant="info" data-testid="run-environment">
          {run.environment}
        </Badge>
      )}
    </TableCell>
  );
}
