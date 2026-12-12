import type { ScriptStepsByFunction } from "@/api/portal/hooks/scriptDrafts";

/**
 * StepsByFunction is where a run's steps went (#3010): the functions that
 * spent the most, each with its own steps (not those of what it calls), so an
 * author finds the one that runs out of steps on real data. A function of a
 * loaded library names its file.
 */
export function StepsByFunction({ rows }: { rows?: ScriptStepsByFunction[] }) {
  if (!rows || rows.length === 0) return null;
  return (
    <div className="space-y-1.5" data-testid="steps-by-function">
      <p className="text-xs text-muted-foreground">Steps by function (the {rows.length === 1 ? "one" : rows.length} that spent the most)</p>
      <div className="overflow-x-auto rounded-md border">
        <table className="w-full text-sm">
          <thead>
            <tr className="bg-muted/50 text-left text-xs text-muted-foreground">
              <th className="px-3 py-1.5 font-medium">Function</th>
              <th className="px-3 py-1.5 font-medium">File</th>
              <th className="px-3 py-1.5 text-right font-medium">Calls</th>
              <th className="px-3 py-1.5 text-right font-medium">Steps</th>
            </tr>
          </thead>
          <tbody className="divide-y">
            {rows.map((r) => (
              <tr key={`${r.file ?? ""}:${r.function}:${r.line}`}>
                <td className="px-3 py-1.5 font-mono">{r.function}</td>
                <td className="px-3 py-1.5 font-mono text-muted-foreground">{r.file || "this script"}</td>
                <td className="px-3 py-1.5 text-right tabular-nums">{r.calls.toLocaleString()}</td>
                <td className="px-3 py-1.5 text-right tabular-nums">{r.steps.toLocaleString()}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
