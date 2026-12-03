import { useState } from "react";
import { MessageSquareWarning } from "lucide-react";
import { PLATFORM_FEEDBACK_PROMPT_PERIODS, usePlatformFeedbackPrompts } from "@/api/admin/hooks";
import { EmptyState } from "@/components/patterns/EmptyState";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { postsPerPrompt } from "./platformFeedbackFormat";

// PlatformFeedbackPrompts is the Prompts and posts tab (#2885): for each
// persona, how many results carried a prompt to post over a period, by what
// prompted it, and how many posts its agents made, so an administrator can see
// whether the prompts are doing anything.
export function PlatformFeedbackPrompts({ enabled, onSettings }: { enabled: boolean | undefined; onSettings: () => void }) {
  const [days, setDays] = useState<number>(PLATFORM_FEEDBACK_PROMPT_PERIODS[0]);
  const { data, isLoading, isError } = usePlatformFeedbackPrompts(days);
  const rows = data?.personas ?? [];

  let body: React.ReactNode;
  if (isError) {
    body = (
      <Alert variant="destructive">
        <AlertDescription>Prompts could not be counted.</AlertDescription>
      </Alert>
    );
  } else if (isLoading) {
    body = <p className="text-sm text-muted-foreground">Loading...</p>;
  } else if (rows.length === 0) {
    body =
      enabled === false ? (
        <EmptyState icon={MessageSquareWarning}>
          Platform feedback is off, so no agent is prompted.{" "}
          <Button variant="link" size="sm" className="h-auto p-0" onClick={onSettings}>
            Turn it on in Settings
          </Button>
        </EmptyState>
      ) : (
        <EmptyState icon={MessageSquareWarning}>No prompts were shown in the last {days} days.</EmptyState>
      );
  } else {
    body = (
      <>
        <div className="hidden overflow-x-auto rounded-md border md:block">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Persona</TableHead>
                <TableHead className="text-right">Refusal</TableHead>
                <TableHead className="text-right">Missing capability</TableHead>
                <TableHead className="text-right">Gate</TableHead>
                <TableHead className="text-right">Pattern</TableHead>
                <TableHead className="text-right">Prompts shown</TableHead>
                <TableHead className="text-right">Posts made</TableHead>
                <TableHead className="text-right">Posts per prompt</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((r) => (
                <TableRow key={r.persona}>
                  <TableCell>{r.persona || "Unknown"}</TableCell>
                  <TableCell className="text-right tabular-nums">{r.prompts.refusal}</TableCell>
                  <TableCell className="text-right tabular-nums">{r.prompts.missing}</TableCell>
                  <TableCell className="text-right tabular-nums">{r.prompts.gate}</TableCell>
                  <TableCell className="text-right tabular-nums">{r.prompts.pattern}</TableCell>
                  <TableCell className="text-right font-semibold tabular-nums">{r.shown}</TableCell>
                  <TableCell className="text-right font-semibold tabular-nums">{r.posts}</TableCell>
                  <TableCell className="text-right tabular-nums text-muted-foreground">{postsPerPrompt(r.posts, r.shown) || "-"}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
        <ul className="space-y-2 md:hidden" aria-label="Prompts by persona">
          {rows.map((r) => (
            <li key={r.persona} className="flex items-baseline justify-between gap-2 rounded-md border p-3">
              <span className="text-sm font-medium">{r.persona || "Unknown"}</span>
              <span className="text-xs text-muted-foreground">
                {r.shown} prompt{r.shown === 1 ? "" : "s"} · {r.posts} post{r.posts === 1 ? "" : "s"}
                {postsPerPrompt(r.posts, r.shown) ? ` · ${postsPerPrompt(r.posts, r.shown)}` : ""}
              </span>
            </li>
          ))}
        </ul>
      </>
    );
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <select
          aria-label="Period"
          className="h-9 rounded-md border bg-background px-2 text-sm"
          value={days}
          onChange={(e) => setDays(Number(e.target.value))}
        >
          {PLATFORM_FEEDBACK_PROMPT_PERIODS.map((d) => (
            <option key={d} value={d}>
              Last {d} days
            </option>
          ))}
        </select>
      </div>
      {body}
      <div className="space-y-1 text-xs text-muted-foreground">
        <p>
          Prompts shown are counted from the audit log of each call whose answer carried the reporting sentence or a pattern
          note. Posts made count every post and every report counted on an existing item. Calls made by automations are
          never prompted.
        </p>
        <p>
          Refusal: a refusal after the session&apos;s first one, from any tool. Missing capability: a tool, parameter or
          action that does not exist, the first time. Gate: a script save refused by a gate that asks for a different
          design. Pattern: repeated calls, paged or cut results, run and patch cycles, or a workaround through another tool.
        </p>
      </div>
    </div>
  );
}
