import { useState } from "react";

import { type KnowledgeChange, type KnowledgeChangeItem, useKnowledgeAction } from "@/api/admin/hooks";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { diffLines } from "@/lib/textDiff";
import { cn } from "@/lib/utils";
import { automationName, itemChangeLabel, when } from "./knowledgeText";

// A held update to a catalog's vendor knowledge (#2880): what it adds,
// changes and removes, each changed page's diff, and Accept or Discard.

export function KnowledgeUpdate({
  catalogID,
  change,
  isReadOnly,
}: {
  catalogID: string;
  change: KnowledgeChange;
  isReadOnly: boolean;
}) {
  const action = useKnowledgeAction();
  const [message, setMessage] = useState<string | null>(null);
  const decide = async (input: "accept" | "discard") => {
    setMessage(null);
    try {
      await action.mutateAsync({ catalogID, input });
    } catch (e) {
      setMessage(e instanceof Error ? e.message : "The update was not decided.");
    }
  };
  const items: { name: string; item: KnowledgeChangeItem }[] = [
    ...change.report.pages.map((p) => ({ name: `${catalogID}/${p.name}`, item: p })),
    ...change.report.automations.map((a) => ({
      name: automationName(catalogID, { name: a.name, kind: a.kind ?? "template" }),
      item: a,
    })),
  ];
  const diffs = change.report.pages.filter((p) => p.change === "changed" && (p.before || p.after));

  return (
    <section aria-label="Update waiting for review" className="space-y-3 rounded-md border p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="warning">Update waiting for review</Badge>
          <span className="text-xs text-muted-foreground">Fetched {when(change.created_at)}</span>
        </div>
        {!isReadOnly && (
          <div className="flex gap-2">
            <Button type="button" variant="outline" size="sm" disabled={action.isPending} onClick={() => decide("discard")}>
              Discard
            </Button>
            <Button type="button" size="sm" disabled={action.isPending} onClick={() => decide("accept")}>
              Accept
            </Button>
          </div>
        )}
      </div>
      <p className="text-xs text-muted-foreground">The pages now served stay as they are until you accept.</p>
      {message && (
        <Alert variant="destructive" role="alert">
          <AlertDescription>{message}</AlertDescription>
        </Alert>
      )}
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Item</TableHead>
            <TableHead>Change</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map(({ name, item }) => (
            <TableRow key={name}>
              <TableCell>
                <code className="text-xs">{name}</code>
              </TableCell>
              <TableCell>{itemChangeLabel(item)}</TableCell>
            </TableRow>
          ))}
          {change.report.held.map((f) => (
            <TableRow key={`held:${f.name}`}>
              <TableCell>
                <code className="text-xs">{f.name}</code>
              </TableCell>
              <TableCell>Held: {f.reason}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {diffs.map((p) => (
        <PageDiff key={p.name} name={`${catalogID}/${p.name}`} before={p.before ?? ""} after={p.after ?? ""} />
      ))}
    </section>
  );
}

function PageDiff({ name, before, after }: { name: string; before: string; after: string }) {
  const lines = diffLines(before, after);
  return (
    <div className="space-y-1">
      <code className="text-xs">{name}</code>
      <pre className="overflow-x-auto rounded-md border bg-muted/30 p-3 font-mono text-xs leading-relaxed">
        {lines.map((l, i) => (
          <div
            // Diff lines have no identity of their own and never reorder.
            key={i}
            className={cn(
              "whitespace-pre",
              l.kind === "added" && "bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
              l.kind === "removed" && "bg-red-500/10 text-red-700 dark:text-red-300",
            )}
          >
            {l.kind === "added" ? "+ " : l.kind === "removed" ? "- " : "  "}
            {l.text || " "}
          </div>
        ))}
      </pre>
    </div>
  );
}
